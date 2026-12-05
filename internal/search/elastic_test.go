package search

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeCluster imitates the few Elasticsearch/OpenSearch endpoints the client
// uses and records what it received.
type fakeCluster struct {
	mu        sync.Mutex
	indexed   bool
	docs      map[string]Document
	lastQuery map[string]any
	auth      string
	failWith  int
	calls     int
}

func newFakeCluster(t *testing.T) (*fakeCluster, *httptest.Server) {
	t.Helper()
	fc := &fakeCluster{docs: map[string]Document{}}
	srv := httptest.NewServer(http.HandlerFunc(fc.serve))
	t.Cleanup(srv.Close)
	return fc, srv
}

func (fc *fakeCluster) serve(w http.ResponseWriter, r *http.Request) {
	fc.mu.Lock()
	defer fc.mu.Unlock()
	fc.calls++
	if u, p, ok := r.BasicAuth(); ok {
		fc.auth = u + ":" + p
	}
	if fc.failWith != 0 {
		w.WriteHeader(fc.failWith)
		return
	}
	body, _ := io.ReadAll(r.Body)
	switch {
	case r.Method == http.MethodHead && r.URL.Path == "/products":
		if fc.indexed {
			w.WriteHeader(http.StatusOK)
		} else {
			w.WriteHeader(http.StatusNotFound)
		}
	case r.Method == http.MethodPut && r.URL.Path == "/products":
		fc.indexed = true
		_, _ = w.Write([]byte(`{"acknowledged":true}`))
	case r.Method == http.MethodPost && r.URL.Path == "/_bulk":
		sc := bufio.NewScanner(bytes.NewReader(body))
		for sc.Scan() {
			var action map[string]map[string]string
			_ = json.Unmarshal(sc.Bytes(), &action)
			if a, ok := action["index"]; ok {
				sc.Scan()
				var d Document
				_ = json.Unmarshal(sc.Bytes(), &d)
				fc.docs[a["_id"]] = d
			}
			if a, ok := action["delete"]; ok {
				delete(fc.docs, a["_id"])
			}
		}
		_, _ = w.Write([]byte(`{"errors":false,"items":[]}`))
	case r.Method == http.MethodPost && r.URL.Path == "/products/_search":
		_ = json.Unmarshal(body, &fc.lastQuery)
		hits := make([]map[string]string, 0, len(fc.docs))
		for id := range fc.docs {
			hits = append(hits, map[string]string{"_id": id})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"hits": map[string]any{"total": map[string]any{"value": len(hits)}, "hits": hits},
		})
	case r.Method == http.MethodGet && r.URL.Path == "/products/_count":
		_ = json.NewEncoder(w).Encode(map[string]any{"count": len(fc.docs)})
	default:
		w.WriteHeader(http.StatusBadRequest)
	}
}

func newClient(t *testing.T, rawURL string) *Elastic {
	t.Helper()
	e, err := NewElastic(Options{URL: rawURL, Index: "products", Timeout: time.Second, Cooldown: time.Minute})
	require.NoError(t, err)
	return e
}

func TestEnsureIndexCreatesOnce(t *testing.T) {
	fc, srv := newFakeCluster(t)
	e := newClient(t, srv.URL)

	require.NoError(t, e.EnsureIndex(context.Background()))
	assert.True(t, fc.indexed)
	callsAfterCreate := fc.calls

	require.NoError(t, e.EnsureIndex(context.Background()))
	assert.Equal(t, callsAfterCreate+1, fc.calls, "second call only checks with HEAD")
}

func TestIndexSearchDeleteRoundTrip(t *testing.T) {
	fc, srv := newFakeCluster(t)
	e := newClient(t, srv.URL)
	ctx := context.Background()

	a, b := uuid.New(), uuid.New()
	require.NoError(t, e.Index(ctx,
		Document{ID: a, Name: "Kopi Arabika Gayo", Price: 85000},
		Document{ID: b, Name: "Teh Hijau Melati", Price: 30000},
	))
	n, err := e.Count(ctx)
	require.NoError(t, err)
	assert.EqualValues(t, 2, n)

	cat := uuid.New()
	res, err := e.Search(ctx, Query{Text: "kopi arbika", CategoryID: &cat, Sort: "relevance", Page: 2, Limit: 5})
	require.NoError(t, err)
	assert.EqualValues(t, 2, res.Total)
	assert.ElementsMatch(t, []uuid.UUID{a, b}, res.IDs)

	// The query that reached the cluster: fuzzy multi_match, category as a
	// filter, page 2 of 5 and relevance sorting.
	q := fc.lastQuery
	assert.EqualValues(t, 5, q["from"])
	assert.EqualValues(t, 5, q["size"])
	boolQ := q["query"].(map[string]any)["bool"].(map[string]any)
	mm := boolQ["must"].(map[string]any)["multi_match"].(map[string]any)
	assert.Equal(t, "kopi arbika", mm["query"])
	assert.Equal(t, "AUTO", mm["fuzziness"])
	assert.Contains(t, boolQ["filter"].([]any)[0].(map[string]any)["term"], "category_id")
	assert.Equal(t, "_score", q["sort"].([]any)[0])

	require.NoError(t, e.Delete(ctx, a))
	n, err = e.Count(ctx)
	require.NoError(t, err)
	assert.EqualValues(t, 1, n)
}

func TestCredentialsFromURL(t *testing.T) {
	fc, srv := newFakeCluster(t)
	withCreds := strings.Replace(srv.URL, "http://", "http://bonsai-user:s3cret@", 1)
	e := newClient(t, withCreds)

	require.NoError(t, e.Ping(context.Background()))
	assert.Equal(t, "bonsai-user:s3cret", fc.auth)
	assert.NotContains(t, e.base, "s3cret", "credentials must not stay in the base URL")
}

func TestBreakerSkipsCallsAfterFailure(t *testing.T) {
	fc, srv := newFakeCluster(t)
	fc.failWith = http.StatusServiceUnavailable
	e := newClient(t, srv.URL)

	_, err := e.Search(context.Background(), Query{Text: "kopi"})
	require.Error(t, err)
	calls := fc.calls

	_, err = e.Search(context.Background(), Query{Text: "kopi"})
	assert.ErrorIs(t, err, ErrUnavailable)
	assert.Equal(t, calls, fc.calls, "open breaker must not call the cluster")
}

func TestSortClause(t *testing.T) {
	assert.Equal(t, map[string]any{"price": "asc"}, sortClause("price", "asc")[0])
	assert.Equal(t, map[string]any{"name.raw": "desc"}, sortClause("name", "DESC")[0])
	assert.Equal(t, "_score", sortClause("relevance", "")[0])
}

func TestNewElasticRejectsBadURL(t *testing.T) {
	_, err := NewElastic(Options{URL: "not a url"})
	assert.Error(t, err)
}
