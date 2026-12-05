// Package database owns the SQL Server connection, migrations and the
// transaction helper shared by all repositories.
package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	mssql "github.com/microsoft/go-mssqldb"
	"go.uber.org/zap"
	"gorm.io/driver/sqlserver"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	"github.com/aulansah/rombong-api/internal/config"
)

// EnsureDatabase creates the application database when it does not exist.
// Used for a local SQL Server and in tests; on Azure SQL the database is
// created in the portal and DB_CREATE_IF_MISSING stays false.
func EnsureDatabase(cfg config.DBConfig) error {
	db, err := sql.Open("sqlserver", cfg.MasterDSN())
	if err != nil {
		return fmt.Errorf("open master connection: %w", err)
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// QUOTENAME escapes the name, so it cannot break out of the statement.
	_, err = db.ExecContext(ctx, `
		IF DB_ID(@p1) IS NULL
		BEGIN
			DECLARE @sql NVARCHAR(400) = N'CREATE DATABASE ' + QUOTENAME(@p1);
			EXEC (@sql);
		END`, cfg.Name)
	if err != nil {
		return fmt.Errorf("create database %s: %w", cfg.Name, err)
	}
	return nil
}

// Connect opens the GORM connection and configures the connection pool.
func Connect(cfg config.DBConfig, log *zap.Logger) (*gorm.DB, error) {
	db, err := gorm.Open(sqlserver.Open(cfg.DSN()), &gorm.Config{
		// GORM's own logger is silenced; errors surface through the
		// application error handler with a request ID attached.
		Logger: gormlogger.Default.LogMode(gormlogger.Silent),
		// TranslateError maps driver errors to gorm.ErrDuplicatedKey etc.,
		// so repositories do not depend on SQL Server error numbers
		// (2627/2601 for a unique key, 547 for a foreign key).
		TranslateError: true,
		NowFunc:        func() time.Time { return time.Now().UTC() },
	})
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}

	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("get sql.DB: %w", err)
	}
	sqlDB.SetMaxOpenConns(cfg.MaxOpenConns)
	sqlDB.SetMaxIdleConns(cfg.MaxIdleConns)
	sqlDB.SetConnMaxLifetime(30 * time.Minute)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := sqlDB.PingContext(ctx); err != nil {
		return nil, fmt.Errorf("ping database: %w", err)
	}

	log.Info("database connected", zap.String("host", cfg.Host), zap.String("name", cfg.Name))
	return db, nil
}

type txKey struct{}

// TxManager lets the service layer define a transaction boundary without
// importing GORM. The transaction travels inside the context, and every
// repository picks it up through FromContext.
type TxManager struct {
	db *gorm.DB
}

func NewTxManager(db *gorm.DB) *TxManager { return &TxManager{db: db} }

// WithinTx runs fn inside one database transaction. Returning an error (or
// panicking) rolls everything back; returning nil commits.
//
// When two transactions lock rows in opposite order, SQL Server picks one
// as the "deadlock victim" and cancels it with error 1205. That transaction
// did nothing wrong, so it is retried a few times before giving up.
func (m *TxManager) WithinTx(ctx context.Context, fn func(ctx context.Context) error) error {
	var err error
	for attempt := 1; attempt <= 3; attempt++ {
		err = m.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			return fn(context.WithValue(ctx, txKey{}, tx))
		})
		if !isDeadlock(err) {
			return err
		}
		time.Sleep(time.Duration(attempt*20) * time.Millisecond)
	}
	return err
}

// isDeadlock reports whether SQL Server cancelled the transaction to break a
// deadlock (error number 1205).
func isDeadlock(err error) bool {
	var sqlErr mssql.Error
	return errors.As(err, &sqlErr) && sqlErr.Number == 1205
}

// FromContext returns the transaction stored in ctx, or fallback when the
// call is not part of a transaction.
func FromContext(ctx context.Context, fallback *gorm.DB) *gorm.DB {
	if tx, ok := ctx.Value(txKey{}).(*gorm.DB); ok {
		return tx
	}
	return fallback.WithContext(ctx)
}
