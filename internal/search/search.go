// Package search keeps a copy of the product catalog in Elasticsearch or
// OpenSearch for typo-tolerant, relevance-ranked product search.
//
// SQL Server stays the source of truth. The search index only answers
// "which product IDs match this text, in which order"; the product service
// then loads those rows from SQL Server, so prices and stock shown to the
// buyer are always current. If the index is lost it can be rebuilt from the
// database at any time (see product.Service.Reindex).
package search

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
)

// ErrDisabled is returned by the no-op engine when SEARCH_ENGINE=sql.
var ErrDisabled = errors.New("search engine disabled")

// Document is the indexed shape of one product.
type Document struct {
	ID          uuid.UUID `json:"id"`
	CategoryID  uuid.UUID `json:"category_id"`
	Name        string    `json:"name"`
	Slug        string    `json:"slug"`
	Description string    `json:"description"`
	Price       int64     `json:"price"`
	Stock       int       `json:"stock"`
	CreatedAt   time.Time `json:"created_at"`
}

// Query is a full-text product search with the same filters as the SQL list.
type Query struct {
	Text       string
	CategoryID *uuid.UUID
	// Sort is relevance, created_at, price or name.
	Sort  string
	Order string // asc or desc
	Page  int
	Limit int
}

// Result holds the matching product IDs in rank order and the total count.
type Result struct {
	IDs   []uuid.UUID
	Total int64
}

// Engine is what the product service needs from a search backend.
type Engine interface {
	// Enabled is false for the no-op engine; callers then use SQL directly.
	Enabled() bool
	// EnsureIndex creates the index with its mapping if it does not exist.
	EnsureIndex(ctx context.Context) error
	Index(ctx context.Context, docs ...Document) error
	Delete(ctx context.Context, ids ...uuid.UUID) error
	Search(ctx context.Context, q Query) (*Result, error)
	Count(ctx context.Context) (int64, error)
	Ping(ctx context.Context) error
}

// Noop is the engine used when search is disabled.
type Noop struct{}

func (Noop) Enabled() bool                                  { return false }
func (Noop) EnsureIndex(context.Context) error              { return nil }
func (Noop) Index(context.Context, ...Document) error       { return nil }
func (Noop) Delete(context.Context, ...uuid.UUID) error     { return nil }
func (Noop) Search(context.Context, Query) (*Result, error) { return nil, ErrDisabled }
func (Noop) Count(context.Context) (int64, error)           { return 0, ErrDisabled }
func (Noop) Ping(context.Context) error                     { return ErrDisabled }
