// Package config loads application configuration from environment variables
// (and an optional .env file for local development) using Viper.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/spf13/viper"
)

type Config struct {
	App       AppConfig
	DB        DBConfig
	Redis     RedisConfig
	JWT       JWTConfig
	CORS      CORSConfig
	RateLimit RateLimitConfig
	Cache     CacheConfig
	Payment   PaymentConfig
	Shipping  ShippingConfig
	Admin     AdminConfig
	Search    SearchConfig
}

// SearchConfig selects the product search backend.
//
//   - Engine "sql" (default): LIKE queries on SQL Server, nothing else to run.
//   - Engine "elastic": Elasticsearch or OpenSearch at URL, with automatic
//     fallback to SQL when it is unreachable.
type SearchConfig struct {
	Engine   string
	URL      string
	Username string
	Password string
	Index    string
	Timeout  time.Duration
}

// Enabled reports whether an external search engine is configured.
func (s SearchConfig) Enabled() bool { return s.Engine == "elastic" }

// ShippingConfig is where the store ships from and how delivery is priced:
// BaseFee plus PerKm for every started kilometre, up to MaxDistanceKm.
type ShippingConfig struct {
	StoreLat      float64
	StoreLng      float64
	BaseFee       int64
	PerKm         int64
	MaxDistanceKm float64
}

type AppConfig struct {
	Name        string
	Env         string
	Port        string
	LogLevel    string
	AutoMigrate bool
	BcryptCost  int
}

type DBConfig struct {
	Host     string
	Port     string
	User     string
	Password string
	Name     string
	// Encrypt is "disable" for a local SQL Server, "true" for Azure SQL.
	Encrypt string
	// TrustServerCert accepts the self-signed certificate of a local SQL
	// Server when Encrypt is "true". Never enable it for Azure SQL.
	TrustServerCert bool
	// CreateIfMissing creates the database on startup (local development).
	// Azure SQL databases are created in the Azure portal instead.
	CreateIfMissing bool
	MaxOpenConns    int
	MaxIdleConns    int
}

// DSN returns the connection URL understood by go-mssqldb:
//
//	sqlserver://user:password@host:1433?database=rombong&encrypt=disable
func (d DBConfig) DSN() string { return d.dsnFor(d.Name) }

// MasterDSN points at the built-in "master" database, used to create the
// application database when it does not exist yet.
func (d DBConfig) MasterDSN() string { return d.dsnFor("master") }

func (d DBConfig) dsnFor(database string) string {
	q := url.Values{}
	q.Set("database", database)
	q.Set("encrypt", d.Encrypt)
	if d.TrustServerCert {
		q.Set("TrustServerCertificate", "true")
	}
	q.Set("app name", "rombong-api")
	u := url.URL{
		Scheme:   "sqlserver",
		User:     url.UserPassword(d.User, d.Password),
		Host:     net.JoinHostPort(d.Host, d.Port),
		RawQuery: q.Encode(),
	}
	return u.String()
}

// RedisConfig connects either with Addr/Password/DB (local Redis) or with a
// single URL. A rediss:// URL enables TLS, which hosted Redis such as Upstash
// requires: rediss://default:password@host:6379
type RedisConfig struct {
	URL      string
	Addr     string
	Password string
	DB       int
	// KeyPrefix is put in front of every key, so several environments can
	// share one Redis database (dev: and prod: on one free Upstash database).
	KeyPrefix string
	// Timeout bounds dial, read and write. Keep it short locally; a hosted
	// Redis over TLS needs a little more.
	Timeout time.Duration
}

type JWTConfig struct {
	Secret     string
	AccessTTL  time.Duration
	RefreshTTL time.Duration
}

type CORSConfig struct {
	AllowOrigins string
}

type RateLimitConfig struct {
	Enabled bool
	Max     int
	Window  time.Duration
}

type CacheConfig struct {
	ProductTTL     time.Duration
	ProductListTTL time.Duration
}

type PaymentConfig struct {
	Expiry time.Duration
	// Provider is "simulated" (default, no real money) or "midtrans".
	Provider string
	Midtrans MidtransConfig
}

// MidtransConfig configures the Midtrans Snap gateway. BaseURL is empty in
// normal use; it is derived from Production and only overridden in tests.
type MidtransConfig struct {
	ServerKey  string
	Production bool
	BaseURL    string
}

// AdminConfig seeds the first admin account at startup. Public registration
// always creates customers, so this is the only way an admin comes to exist.
type AdminConfig struct {
	Name     string
	Email    string
	Password string
}

// IsProduction reports whether the app runs with production settings.
func (c *Config) IsProduction() bool { return c.App.Env == "production" }

// Load reads configuration. Real environment variables always win over the
// .env file, which keeps the same binary usable locally and in containers.
func Load() (*Config, error) {
	v := viper.New()
	v.SetConfigFile(".env")
	v.SetConfigType("env")
	v.AutomaticEnv()
	setDefaults(v)

	if err := v.ReadInConfig(); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("read .env: %w", err)
	}

	cfg := &Config{
		App: AppConfig{
			Name:        v.GetString("APP_NAME"),
			Env:         v.GetString("APP_ENV"),
			Port:        v.GetString("APP_PORT"),
			LogLevel:    v.GetString("LOG_LEVEL"),
			AutoMigrate: v.GetBool("AUTO_MIGRATE"),
			BcryptCost:  v.GetInt("BCRYPT_COST"),
		},
		DB: DBConfig{
			Host:            v.GetString("DB_HOST"),
			Port:            v.GetString("DB_PORT"),
			User:            v.GetString("DB_USER"),
			Password:        v.GetString("DB_PASSWORD"),
			Name:            v.GetString("DB_NAME"),
			Encrypt:         v.GetString("DB_ENCRYPT"),
			TrustServerCert: v.GetBool("DB_TRUST_SERVER_CERT"),
			CreateIfMissing: v.GetBool("DB_CREATE_IF_MISSING"),
			MaxOpenConns:    v.GetInt("DB_MAX_OPEN_CONNS"),
			MaxIdleConns:    v.GetInt("DB_MAX_IDLE_CONNS"),
		},
		Redis: RedisConfig{
			URL:       strings.TrimSpace(v.GetString("REDIS_URL")),
			Addr:      v.GetString("REDIS_ADDR"),
			Password:  v.GetString("REDIS_PASSWORD"),
			DB:        v.GetInt("REDIS_DB"),
			KeyPrefix: v.GetString("REDIS_KEY_PREFIX"),
			Timeout:   v.GetDuration("REDIS_TIMEOUT"),
		},
		JWT: JWTConfig{
			Secret:     v.GetString("JWT_SECRET"),
			AccessTTL:  v.GetDuration("JWT_ACCESS_TTL"),
			RefreshTTL: v.GetDuration("JWT_REFRESH_TTL"),
		},
		CORS: CORSConfig{AllowOrigins: v.GetString("CORS_ALLOW_ORIGINS")},
		RateLimit: RateLimitConfig{
			Enabled: v.GetBool("RATE_LIMIT_ENABLED"),
			Max:     v.GetInt("RATE_LIMIT_MAX"),
			Window:  v.GetDuration("RATE_LIMIT_WINDOW"),
		},
		Cache: CacheConfig{
			ProductTTL:     v.GetDuration("CACHE_PRODUCT_TTL"),
			ProductListTTL: v.GetDuration("CACHE_PRODUCT_LIST_TTL"),
		},
		Payment: PaymentConfig{
			Expiry:   v.GetDuration("PAYMENT_EXPIRY"),
			Provider: strings.ToLower(strings.TrimSpace(v.GetString("PAYMENT_PROVIDER"))),
			Midtrans: MidtransConfig{
				ServerKey:  strings.TrimSpace(v.GetString("MIDTRANS_SERVER_KEY")),
				Production: v.GetBool("MIDTRANS_PRODUCTION"),
			},
		},
		Shipping: ShippingConfig{
			StoreLat:      v.GetFloat64("STORE_LAT"),
			StoreLng:      v.GetFloat64("STORE_LNG"),
			BaseFee:       v.GetInt64("SHIPPING_BASE_FEE"),
			PerKm:         v.GetInt64("SHIPPING_PER_KM"),
			MaxDistanceKm: v.GetFloat64("SHIPPING_MAX_KM"),
		},
		Admin: AdminConfig{
			Name:     v.GetString("ADMIN_NAME"),
			Email:    strings.ToLower(strings.TrimSpace(v.GetString("ADMIN_EMAIL"))),
			Password: v.GetString("ADMIN_PASSWORD"),
		},
		Search: SearchConfig{
			Engine:   strings.ToLower(strings.TrimSpace(v.GetString("SEARCH_ENGINE"))),
			URL:      strings.TrimSpace(v.GetString("SEARCH_URL")),
			Username: v.GetString("SEARCH_USERNAME"),
			Password: v.GetString("SEARCH_PASSWORD"),
			Index:    strings.TrimSpace(v.GetString("SEARCH_INDEX")),
			Timeout:  v.GetDuration("SEARCH_TIMEOUT"),
		},
	}

	if err := cfg.validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

func setDefaults(v *viper.Viper) {
	v.SetDefault("APP_NAME", "rombong-api")
	v.SetDefault("APP_ENV", "development")
	v.SetDefault("APP_PORT", "8080")
	v.SetDefault("LOG_LEVEL", "info")
	v.SetDefault("AUTO_MIGRATE", true)
	v.SetDefault("BCRYPT_COST", 12)

	v.SetDefault("DB_HOST", "localhost")
	v.SetDefault("DB_PORT", "1433")
	v.SetDefault("DB_USER", "sa")
	v.SetDefault("DB_PASSWORD", "Rombong#2026")
	v.SetDefault("DB_NAME", "rombong")
	v.SetDefault("DB_ENCRYPT", "disable")
	v.SetDefault("DB_TRUST_SERVER_CERT", false)
	v.SetDefault("DB_CREATE_IF_MISSING", true)
	v.SetDefault("DB_MAX_OPEN_CONNS", 25)
	v.SetDefault("DB_MAX_IDLE_CONNS", 5)

	v.SetDefault("REDIS_ADDR", "localhost:6379")
	v.SetDefault("REDIS_PASSWORD", "")
	v.SetDefault("REDIS_DB", 0)
	v.SetDefault("REDIS_URL", "")
	v.SetDefault("REDIS_KEY_PREFIX", "")
	v.SetDefault("REDIS_TIMEOUT", "500ms")

	v.SetDefault("SEARCH_ENGINE", "sql")
	v.SetDefault("SEARCH_URL", "")
	v.SetDefault("SEARCH_USERNAME", "")
	v.SetDefault("SEARCH_PASSWORD", "")
	v.SetDefault("SEARCH_INDEX", "rombong-products")
	v.SetDefault("SEARCH_TIMEOUT", "3s")

	v.SetDefault("JWT_SECRET", "")
	v.SetDefault("JWT_ACCESS_TTL", "15m")
	v.SetDefault("JWT_REFRESH_TTL", "168h")

	v.SetDefault("CORS_ALLOW_ORIGINS", "http://localhost:3000,http://localhost:5173")

	v.SetDefault("RATE_LIMIT_ENABLED", true)
	v.SetDefault("RATE_LIMIT_MAX", 100)
	v.SetDefault("RATE_LIMIT_WINDOW", "1m")

	v.SetDefault("CACHE_PRODUCT_TTL", "10m")
	v.SetDefault("CACHE_PRODUCT_LIST_TTL", "2m")

	v.SetDefault("PAYMENT_EXPIRY", "30m")
	v.SetDefault("PAYMENT_PROVIDER", "simulated")
	// Store in Depok; local courier pricing.
	v.SetDefault("STORE_LAT", -6.4025)
	v.SetDefault("STORE_LNG", 106.7942)
	v.SetDefault("SHIPPING_BASE_FEE", 8000)
	v.SetDefault("SHIPPING_PER_KM", 2500)
	v.SetDefault("SHIPPING_MAX_KM", 40)
	v.SetDefault("MIDTRANS_SERVER_KEY", "")
	v.SetDefault("MIDTRANS_PRODUCTION", false)

	v.SetDefault("ADMIN_NAME", "Administrator")
	v.SetDefault("ADMIN_EMAIL", "")
	v.SetDefault("ADMIN_PASSWORD", "")
}

// validate fails fast on configuration that would make the app insecure or
// unable to start, instead of discovering it on the first request.
func (c *Config) validate() error {
	if len(c.JWT.Secret) < 32 {
		return errors.New("JWT_SECRET must be set and at least 32 characters long")
	}
	if c.JWT.AccessTTL <= 0 || c.JWT.RefreshTTL <= 0 {
		return errors.New("JWT_ACCESS_TTL and JWT_REFRESH_TTL must be positive durations")
	}
	if c.App.BcryptCost < 4 || c.App.BcryptCost > 31 {
		return errors.New("BCRYPT_COST must be between 4 and 31")
	}
	switch c.DB.Encrypt {
	case "disable", "false", "true", "strict":
	default:
		return errors.New("DB_ENCRYPT must be disable, false, true or strict")
	}
	if c.IsProduction() && c.DB.Encrypt == "disable" {
		return errors.New("DB_ENCRYPT must not be 'disable' in production (Azure SQL requires encryption)")
	}
	if c.IsProduction() && strings.TrimSpace(c.CORS.AllowOrigins) == "*" {
		return errors.New("CORS_ALLOW_ORIGINS must not be '*' in production")
	}
	if c.Redis.URL != "" {
		u, err := url.Parse(c.Redis.URL)
		if err != nil || (u.Scheme != "redis" && u.Scheme != "rediss") {
			return errors.New("REDIS_URL must start with redis:// or rediss://")
		}
	}
	switch c.Search.Engine {
	case "sql":
	case "elastic", "elasticsearch", "opensearch":
		c.Search.Engine = "elastic"
		u, err := url.Parse(c.Search.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return errors.New("SEARCH_URL must be an http(s) URL when SEARCH_ENGINE=elastic")
		}
		if c.Search.Index == "" {
			return errors.New("SEARCH_INDEX must not be empty")
		}
	default:
		return errors.New("SEARCH_ENGINE must be 'sql' or 'elastic'")
	}
	switch c.Payment.Provider {
	case "", "simulated":
	case "midtrans":
		if c.Payment.Midtrans.ServerKey == "" {
			return errors.New("MIDTRANS_SERVER_KEY is required when PAYMENT_PROVIDER=midtrans")
		}
	default:
		return errors.New("PAYMENT_PROVIDER must be 'simulated' or 'midtrans'")
	}
	return nil
}
