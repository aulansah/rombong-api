package product

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/aulansah/rombong-api/internal/cache"
	"github.com/aulansah/rombong-api/internal/search"
	"github.com/aulansah/rombong-api/internal/utils"
	"github.com/aulansah/rombong-api/pkg/apperror"
)

// Repository is what the service needs from the persistence layer.
type Repository interface {
	Create(ctx context.Context, p *Product) error
	Update(ctx context.Context, p *Product) error
	Delete(ctx context.Context, id uuid.UUID) error
	FindByID(ctx context.Context, id uuid.UUID) (*Product, error)
	List(ctx context.Context, f ListFilter) ([]Product, int64, error)
	SetStock(ctx context.Context, id uuid.UUID, stock int) error
	// FindByIDs loads several products; the result order is not defined.
	FindByIDs(ctx context.Context, ids []uuid.UUID) ([]Product, error)
	// Batch returns products ordered by ID, used to rebuild the search index.
	Batch(ctx context.Context, offset, limit int) ([]Product, error)
}

// CategoryChecker validates a category reference.
type CategoryChecker interface {
	Exists(ctx context.Context, id uuid.UUID) (bool, error)
}

// allowedSorts whitelists the sort options. "relevance" only exists for
// text searches; the SQL fallback maps it to created_at.
var allowedSorts = map[string]bool{"relevance": true, "created_at": true, "price": true, "name": true}

const listVersionKey = "products:list:version"

type Service struct {
	repo       Repository
	categories CategoryChecker
	cache      cache.Cache
	search     search.Engine
	log        *zap.Logger
	detailTTL  time.Duration
	listTTL    time.Duration
}

// NewService wires the product service. engine may be search.Noop{} when
// SEARCH_ENGINE=sql.
func NewService(repo Repository, categories CategoryChecker, c cache.Cache, engine search.Engine, log *zap.Logger, detailTTL, listTTL time.Duration) *Service {
	if engine == nil {
		engine = search.Noop{}
	}
	return &Service{repo: repo, categories: categories, cache: c, search: engine, log: log, detailTTL: detailTTL, listTTL: listTTL}
}

func (s *Service) Create(ctx context.Context, req SaveRequest) (*Response, error) {
	categoryID, err := s.resolveCategory(ctx, req.CategoryID)
	if err != nil {
		return nil, err
	}

	// A random suffix keeps slugs unique without a retry loop, so two
	// products may share the same name.
	suffix, err := utils.RandomHex(3)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	name := strings.TrimSpace(req.Name)
	p := &Product{
		CategoryID:  categoryID,
		Name:        name,
		Slug:        strings.Trim(utils.Slugify(name)+"-"+suffix, "-"),
		Description: strings.TrimSpace(req.Description),
		Price:       req.Price,
		Stock:       *req.Stock,
	}
	if err := s.repo.Create(ctx, p); err != nil {
		if errors.Is(err, apperror.ErrDuplicate) {
			return nil, apperror.Conflict("Product slug already exists, please retry")
		}
		return nil, apperror.Internal(err)
	}

	s.syncIndex(ctx, p.ID)
	s.invalidateLists(ctx)
	res := ToResponse(p)
	return &res, nil
}

// Get returns a product using the cache-aside strategy:
//
//  1. Try Redis.
//  2. On a miss (or any Redis error) read SQL Server.
//  3. Store the result in Redis with a TTL for the next reader.
//
// Redis errors are logged and otherwise ignored: the cache may only ever make
// a request faster, never make it fail.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (*Response, error) {
	key := detailKey(id)

	var cached Response
	found, err := s.cache.Get(ctx, key, &cached)
	if err != nil {
		s.log.Warn("product cache read failed", zap.Error(err))
	}
	if found {
		return &cached, nil
	}

	p, err := s.repo.FindByID(ctx, id)
	if errors.Is(err, apperror.ErrNotFound) {
		return nil, apperror.NotFound("Product not found")
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}

	res := ToResponse(p)
	if err := s.cache.Set(ctx, key, res, s.detailTTL); err != nil {
		s.log.Warn("product cache write failed", zap.Error(err))
	}
	return &res, nil
}

// List returns one page of products, cached per distinct query.
//
// List keys cannot be invalidated one by one (there is one per filter
// combination), so every key embeds a version number. Any write bumps the
// version with INCR, which makes all old list keys unreachable; they then
// expire on their own through the TTL.
func (s *Service) List(ctx context.Context, f ListFilter) (*ListResult, error) {
	f = normalizeFilter(f)
	key, cacheable := s.listKey(ctx, f)

	if cacheable {
		var cached ListResult
		found, err := s.cache.Get(ctx, key, &cached)
		if err != nil {
			s.log.Warn("product list cache read failed", zap.Error(err))
		}
		if found {
			return &cached, nil
		}
	}

	result, err := s.fetchList(ctx, f)
	if err != nil {
		return nil, err
	}

	if cacheable {
		if err := s.cache.Set(ctx, key, result, s.listTTL); err != nil {
			s.log.Warn("product list cache write failed", zap.Error(err))
		}
	}
	return result, nil
}

// fetchList answers a list request from the search engine when the request
// is a text search and the engine is enabled, and from SQL Server otherwise.
//
// Any search engine failure falls back to SQL: the buyer gets plain
// substring matching instead of an error page.
func (s *Service) fetchList(ctx context.Context, f ListFilter) (*ListResult, error) {
	if f.Search != "" && s.search.Enabled() {
		result, err := s.searchList(ctx, f)
		if err == nil {
			return result, nil
		}
		s.log.Warn("search engine failed, falling back to SQL", zap.Error(err))
	}

	sqlFilter := f
	if sqlFilter.Sort == "relevance" {
		sqlFilter.Sort, sqlFilter.Order = "created_at", "desc"
	}
	products, total, err := s.repo.List(ctx, sqlFilter)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	result := &ListResult{Items: make([]Response, 0, len(products)), Total: total}
	for i := range products {
		result.Items = append(result.Items, ToResponse(&products[i]))
	}
	return result, nil
}

// searchList asks the engine for matching IDs, then loads the rows from SQL
// Server and returns them in the engine's rank order. Reading the rows from
// the database means price and stock are never stale, even if the index is.
func (s *Service) searchList(ctx context.Context, f ListFilter) (*ListResult, error) {
	res, err := s.search.Search(ctx, search.Query{
		Text: f.Search, CategoryID: f.CategoryID, Sort: f.Sort, Order: f.Order, Page: f.Page, Limit: f.Limit,
	})
	if err != nil {
		return nil, err
	}
	result := &ListResult{Items: make([]Response, 0, len(res.IDs)), Total: res.Total}
	if len(res.IDs) == 0 {
		return result, nil
	}
	products, err := s.repo.FindByIDs(ctx, res.IDs)
	if err != nil {
		return nil, err
	}
	byID := make(map[uuid.UUID]*Product, len(products))
	for i := range products {
		byID[products[i].ID] = &products[i]
	}
	for _, id := range res.IDs {
		// A hit that is no longer in the database (deleted while the index
		// was unreachable) is skipped rather than shown.
		if p, ok := byID[id]; ok {
			result.Items = append(result.Items, ToResponse(p))
		}
	}
	return result, nil
}

func (s *Service) Update(ctx context.Context, id uuid.UUID, req SaveRequest) (*Response, error) {
	p, err := s.repo.FindByID(ctx, id)
	if errors.Is(err, apperror.ErrNotFound) {
		return nil, apperror.NotFound("Product not found")
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}

	categoryID, err := s.resolveCategory(ctx, req.CategoryID)
	if err != nil {
		return nil, err
	}

	// The slug is intentionally left unchanged: it is part of public URLs.
	p.CategoryID = categoryID
	p.Name = strings.TrimSpace(req.Name)
	p.Description = strings.TrimSpace(req.Description)
	p.Price = req.Price
	p.Stock = *req.Stock
	if err := s.repo.Update(ctx, p); err != nil {
		return nil, apperror.Internal(err)
	}

	s.InvalidateCache(ctx, id)
	res := ToResponse(p)
	return &res, nil
}

func (s *Service) UpdateStock(ctx context.Context, id uuid.UUID, req StockRequest) (*Response, error) {
	if _, err := s.repo.FindByID(ctx, id); err != nil {
		if errors.Is(err, apperror.ErrNotFound) {
			return nil, apperror.NotFound("Product not found")
		}
		return nil, apperror.Internal(err)
	}
	if err := s.repo.SetStock(ctx, id, *req.Stock); err != nil {
		return nil, apperror.Internal(err)
	}
	s.InvalidateCache(ctx, id)
	return s.Get(ctx, id)
}

func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	if _, err := s.repo.FindByID(ctx, id); err != nil {
		if errors.Is(err, apperror.ErrNotFound) {
			return apperror.NotFound("Product not found")
		}
		return apperror.Internal(err)
	}
	if err := s.repo.Delete(ctx, id); err != nil {
		return apperror.Internal(err)
	}
	s.InvalidateCache(ctx, id)
	return nil
}

// InvalidateCache refreshes everything derived from the given products: it
// updates their search documents, removes their cached details and
// invalidates every cached list. It is called after any write, including
// stock changes made by the order module.
//
// It runs after the database write. If Redis or the search engine is down at
// that moment the stale copy survives until its TTL or the next reindex,
// which is the accepted trade-off: bounded staleness instead of failed
// writes.
func (s *Service) InvalidateCache(ctx context.Context, ids ...uuid.UUID) {
	s.syncIndex(ctx, ids...)
	keys := make([]string, 0, len(ids))
	for _, id := range ids {
		keys = append(keys, detailKey(id))
	}
	if err := s.cache.Delete(ctx, keys...); err != nil {
		s.log.Warn("product cache invalidation failed", zap.Error(err))
	}
	s.invalidateLists(ctx)
}

// syncIndex copies the current database state of the given products to the
// search engine: products that still exist are (re)indexed, the rest are
// removed from the index.
func (s *Service) syncIndex(ctx context.Context, ids ...uuid.UUID) {
	if !s.search.Enabled() || len(ids) == 0 {
		return
	}
	products, err := s.repo.FindByIDs(ctx, ids)
	if err != nil {
		s.log.Warn("search sync: load products failed", zap.Error(err))
		return
	}
	found := make(map[uuid.UUID]bool, len(products))
	docs := make([]search.Document, 0, len(products))
	for i := range products {
		found[products[i].ID] = true
		docs = append(docs, ToDocument(&products[i]))
	}
	var gone []uuid.UUID
	for _, id := range ids {
		if !found[id] {
			gone = append(gone, id)
		}
	}
	if err := s.search.Index(ctx, docs...); err != nil {
		s.log.Warn("search sync: index failed", zap.Error(err))
	}
	if err := s.search.Delete(ctx, gone...); err != nil {
		s.log.Warn("search sync: delete failed", zap.Error(err))
	}
}

// reindexBatch is how many products are sent per _bulk request.
const reindexBatch = 200

// Reindex rebuilds the search index from SQL Server and returns how many
// products were indexed. Admins call it after restoring a database or when
// the index drifted while the engine was unreachable.
func (s *Service) Reindex(ctx context.Context) (int, error) {
	if !s.search.Enabled() {
		return 0, apperror.BadRequest("Search engine is disabled (SEARCH_ENGINE=sql)")
	}
	if err := s.search.EnsureIndex(ctx); err != nil {
		return 0, apperror.Internal(err)
	}
	total := 0
	for offset := 0; ; offset += reindexBatch {
		products, err := s.repo.Batch(ctx, offset, reindexBatch)
		if err != nil {
			return total, apperror.Internal(err)
		}
		if len(products) == 0 {
			break
		}
		docs := make([]search.Document, 0, len(products))
		for i := range products {
			docs = append(docs, ToDocument(&products[i]))
		}
		if err := s.search.Index(ctx, docs...); err != nil {
			return total, apperror.Internal(err)
		}
		total += len(docs)
		if len(products) < reindexBatch {
			break
		}
	}
	s.invalidateLists(ctx)
	return total, nil
}

// PrepareSearch runs at startup: it creates the index and fills it when it
// is empty, so a fresh Bonsai cluster or local Elasticsearch works without a
// manual reindex. Failures are logged only; the API still starts and
// searches fall back to SQL.
func (s *Service) PrepareSearch(ctx context.Context) {
	if !s.search.Enabled() {
		return
	}
	if err := s.search.EnsureIndex(ctx); err != nil {
		s.log.Warn("search index not ready, using SQL search for now", zap.Error(err))
		return
	}
	n, err := s.search.Count(ctx)
	if err != nil {
		s.log.Warn("search index count failed", zap.Error(err))
		return
	}
	if n > 0 {
		return
	}
	indexed, err := s.Reindex(ctx)
	if err != nil {
		s.log.Warn("initial search reindex failed", zap.Error(err))
		return
	}
	s.log.Info("search index built", zap.Int("products", indexed))
}

func (s *Service) invalidateLists(ctx context.Context) {
	if _, err := s.cache.Incr(ctx, listVersionKey); err != nil {
		s.log.Warn("product list cache invalidation failed", zap.Error(err))
	}
}

// listKey builds the versioned cache key. When the version cannot be read
// the list is simply not cached for this request.
func (s *Service) listKey(ctx context.Context, f ListFilter) (string, bool) {
	var version int64
	if _, err := s.cache.Get(ctx, listVersionKey, &version); err != nil {
		s.log.Warn("product list version read failed", zap.Error(err))
		return "", false
	}
	raw, err := json.Marshal(f)
	if err != nil {
		return "", false
	}
	sum := sha1.Sum(raw)
	return fmt.Sprintf("products:list:v%d:%s", version, hex.EncodeToString(sum[:])), true
}

func (s *Service) resolveCategory(ctx context.Context, raw string) (uuid.UUID, error) {
	id, err := uuid.Parse(raw)
	if err != nil {
		return uuid.Nil, apperror.BadRequest("Invalid category_id")
	}
	ok, err := s.categories.Exists(ctx, id)
	if err != nil {
		return uuid.Nil, apperror.Internal(err)
	}
	if !ok {
		return uuid.Nil, apperror.BadRequest("Category does not exist")
	}
	return id, nil
}

func normalizeFilter(f ListFilter) ListFilter {
	f.Search = strings.TrimSpace(f.Search)
	f.Sort = strings.ToLower(f.Sort)
	// Searches default to the best match first; plain listing to newest.
	if f.Sort == "" && f.Search != "" {
		f.Sort = "relevance"
	}
	if !allowedSorts[f.Sort] || (f.Sort == "relevance" && f.Search == "") {
		f.Sort = "created_at"
	}
	f.Order = strings.ToLower(f.Order)
	if f.Order != "asc" && f.Order != "desc" {
		f.Order = "desc"
	}
	p := utils.NewPagination(f.Page, f.Limit)
	f.Page, f.Limit = p.Page, p.Limit
	return f
}

func detailKey(id uuid.UUID) string { return "product:" + id.String() }
