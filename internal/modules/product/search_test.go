package product

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aulansah/rombong-api/internal/search"
)

// fakeEngine is an in-memory search.Engine. Search returns the indexed IDs
// in reverse insertion order, so tests can prove the service keeps the
// engine's ranking instead of the database order.
type fakeEngine struct {
	docs    map[uuid.UUID]search.Document
	order   []uuid.UUID
	fail    error
	queries []search.Query
}

func newFakeEngine() *fakeEngine { return &fakeEngine{docs: map[uuid.UUID]search.Document{}} }

func (f *fakeEngine) Enabled() bool                     { return true }
func (f *fakeEngine) EnsureIndex(context.Context) error { return f.fail }
func (f *fakeEngine) Ping(context.Context) error        { return f.fail }

func (f *fakeEngine) Index(_ context.Context, docs ...search.Document) error {
	if f.fail != nil {
		return f.fail
	}
	for _, d := range docs {
		if _, ok := f.docs[d.ID]; !ok {
			f.order = append(f.order, d.ID)
		}
		f.docs[d.ID] = d
	}
	return nil
}

func (f *fakeEngine) Delete(_ context.Context, ids ...uuid.UUID) error {
	if f.fail != nil {
		return f.fail
	}
	for _, id := range ids {
		delete(f.docs, id)
	}
	return nil
}

func (f *fakeEngine) Search(_ context.Context, q search.Query) (*search.Result, error) {
	f.queries = append(f.queries, q)
	if f.fail != nil {
		return nil, f.fail
	}
	res := &search.Result{}
	for i := len(f.order) - 1; i >= 0; i-- {
		if _, ok := f.docs[f.order[i]]; ok {
			res.IDs = append(res.IDs, f.order[i])
		}
	}
	res.Total = int64(len(res.IDs))
	return res, nil
}

func (f *fakeEngine) Count(context.Context) (int64, error) { return int64(len(f.docs)), f.fail }

func newSearchService(t *testing.T) (*Service, *fakeRepo, *fakeEngine) {
	t.Helper()
	svc, repo, _ := newTestService(t)
	engine := newFakeEngine()
	svc.search = engine
	return svc, repo, engine
}

func TestSearch_WritesAreSyncedToTheIndex(t *testing.T) {
	svc, _, engine := newSearchService(t)
	ctx := context.Background()

	p, err := svc.Create(ctx, validRequest())
	require.NoError(t, err)
	require.Contains(t, engine.docs, p.ID, "create indexes the product")

	req := validRequest()
	req.Name = "Kopi Robusta"
	_, err = svc.Update(ctx, p.ID, req)
	require.NoError(t, err)
	assert.Equal(t, "Kopi Robusta", engine.docs[p.ID].Name, "update replaces the document")

	_, err = svc.UpdateStock(ctx, p.ID, StockRequest{Stock: intPtr(3)})
	require.NoError(t, err)
	assert.Equal(t, 3, engine.docs[p.ID].Stock)

	require.NoError(t, svc.Delete(ctx, p.ID))
	assert.NotContains(t, engine.docs, p.ID, "delete removes the document")
}

func TestSearch_TextQueriesUseTheEngineInItsOrder(t *testing.T) {
	svc, repo, engine := newSearchService(t)
	ctx := context.Background()
	first, err := svc.Create(ctx, validRequest())
	require.NoError(t, err)
	second, err := svc.Create(ctx, validRequest())
	require.NoError(t, err)
	repo.listCalls = 0

	res, err := svc.List(ctx, ListFilter{Search: "kopi arbika", Page: 1, Limit: 10})
	require.NoError(t, err)

	assert.Equal(t, 0, repo.listCalls, "SQL LIKE is not used when the engine answers")
	require.Len(t, res.Items, 2)
	assert.Equal(t, second.ID, res.Items[0].ID, "engine ranking is kept")
	assert.Equal(t, first.ID, res.Items[1].ID)
	assert.Equal(t, "relevance", engine.queries[0].Sort, "searches default to relevance")
}

func TestSearch_PlainListingStaysOnSQL(t *testing.T) {
	svc, repo, engine := newSearchService(t)
	_, err := svc.Create(context.Background(), validRequest())
	require.NoError(t, err)

	_, err = svc.List(context.Background(), ListFilter{Page: 1, Limit: 10})
	require.NoError(t, err)
	assert.Equal(t, 1, repo.listCalls)
	assert.Empty(t, engine.queries)
}

func TestSearch_EngineDownFallsBackToSQL(t *testing.T) {
	svc, repo, engine := newSearchService(t)
	ctx := context.Background()
	_, err := svc.Create(ctx, validRequest())
	require.NoError(t, err)

	engine.fail = errors.New("connection refused")
	res, err := svc.List(ctx, ListFilter{Search: "kopi", Page: 1, Limit: 10})

	require.NoError(t, err, "an engine outage must not fail the search")
	assert.Equal(t, 1, repo.listCalls, "SQL answered instead")
	assert.Len(t, res.Items, 1)

	_, err = svc.Create(ctx, validRequest())
	assert.NoError(t, err, "writes succeed while the engine is down")
}

func TestSearch_StaleHitsAreSkipped(t *testing.T) {
	svc, repo, engine := newSearchService(t)
	ctx := context.Background()
	p, err := svc.Create(ctx, validRequest())
	require.NoError(t, err)

	// The product vanished from SQL Server while the index still has it.
	delete(repo.products, p.ID)
	res, err := svc.List(ctx, ListFilter{Search: "kopi", Page: 1, Limit: 10})
	require.NoError(t, err)
	assert.Empty(t, res.Items)
	assert.Contains(t, engine.docs, p.ID)
}

func TestReindex(t *testing.T) {
	svc, repo, engine := newSearchService(t)
	ctx := context.Background()
	for i := 0; i < reindexBatch+5; i++ {
		id := uuid.New()
		repo.products[id] = &Product{ID: id, Name: "Produk"}
	}

	n, err := svc.Reindex(ctx)
	require.NoError(t, err)
	assert.Equal(t, reindexBatch+5, n, "every batch is indexed")
	assert.Len(t, engine.docs, reindexBatch+5)
}

func TestReindex_DisabledEngine(t *testing.T) {
	svc, _, _ := newTestService(t)
	_, err := svc.Reindex(context.Background())
	assert.Error(t, err)
}

func TestPrepareSearch_FillsAnEmptyIndexOnly(t *testing.T) {
	svc, repo, engine := newSearchService(t)
	id := uuid.New()
	repo.products[id] = &Product{ID: id, Name: "Kopi"}

	svc.PrepareSearch(context.Background())
	assert.Len(t, engine.docs, 1)

	other := uuid.New()
	repo.products[other] = &Product{ID: other, Name: "Teh"}
	svc.PrepareSearch(context.Background())
	assert.Len(t, engine.docs, 1, "a non-empty index is left alone")
}
