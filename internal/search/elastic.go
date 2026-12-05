package search

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
)

// ErrUnavailable is returned without calling the server while the circuit
// breaker is open, i.e. shortly after the engine failed.
var ErrUnavailable = errors.New("search engine temporarily unavailable")

// Elastic talks to Elasticsearch (8.x/9.x) or OpenSearch (2.x/3.x) over their
// REST API with plain net/http.
//
// The official Go clients are not used on purpose: the Elasticsearch client
// refuses to talk to OpenSearch and the OpenSearch client is a different
// package. The handful of endpoints used here (_bulk, _search, _count and
// index creation) are identical in both, so one small client covers the
// local Elasticsearch and the hosted OpenSearch on Bonsai.
type Elastic struct {
	base     string // scheme://host[:port], no trailing slash
	index    string
	username string
	password string
	http     *http.Client

	// Circuit breaker: after a failure, calls are skipped until downUntil so
	// a dead engine costs one timeout, not one timeout per request.
	downUntil atomic.Int64
	cooldown  time.Duration
}

// Options configures NewElastic.
type Options struct {
	// URL is the cluster address. Credentials may be embedded, as Bonsai
	// shows them: https://user:pass@host.bonsaisearch.net
	URL      string
	Username string
	Password string
	Index    string
	Timeout  time.Duration
	// Cooldown is how long the breaker stays open after a failure.
	Cooldown time.Duration
}

// NewElastic validates the URL and builds the client.
func NewElastic(o Options) (*Elastic, error) {
	u, err := url.Parse(strings.TrimSpace(o.URL))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("invalid SEARCH_URL %q", o.URL)
	}
	username, password := o.Username, o.Password
	if u.User != nil && username == "" {
		username = u.User.Username()
		password, _ = u.User.Password()
	}
	if o.Timeout <= 0 {
		o.Timeout = 3 * time.Second
	}
	if o.Cooldown <= 0 {
		o.Cooldown = 30 * time.Second
	}
	if o.Index == "" {
		o.Index = "rombong-products"
	}
	return &Elastic{
		base:     u.Scheme + "://" + u.Host + strings.TrimRight(u.Path, "/"),
		index:    o.Index,
		username: username,
		password: password,
		http:     &http.Client{Timeout: o.Timeout},
		cooldown: o.Cooldown,
	}, nil
}

func (e *Elastic) Enabled() bool { return true }

// indexSettings defines how product text is analyzed.
//
//   - name and description use the built-in "indonesian" analyzer, which
//     removes Indonesian stop words and stems words ("minuman" ~ "minum").
//   - name.raw is a lowercased keyword used for alphabetical sorting.
//   - IDs are keywords: matched exactly, never analyzed.
var indexSettings = map[string]any{
	"settings": map[string]any{
		"number_of_shards":   1,
		"number_of_replicas": 0,
		"analysis": map[string]any{
			"normalizer": map[string]any{
				"lowercase": map[string]any{"type": "custom", "filter": []string{"lowercase"}},
			},
		},
	},
	"mappings": map[string]any{
		"properties": map[string]any{
			"id":          map[string]any{"type": "keyword"},
			"category_id": map[string]any{"type": "keyword"},
			"name": map[string]any{
				"type":     "text",
				"analyzer": "indonesian",
				"fields": map[string]any{
					"raw": map[string]any{"type": "keyword", "normalizer": "lowercase"},
				},
			},
			"slug":        map[string]any{"type": "keyword"},
			"description": map[string]any{"type": "text", "analyzer": "indonesian"},
			"price":       map[string]any{"type": "long"},
			"stock":       map[string]any{"type": "integer"},
			"created_at":  map[string]any{"type": "date"},
		},
	},
}

// EnsureIndex creates the index on first use. HEAD returns 200 when it
// exists and 404 when it does not.
func (e *Elastic) EnsureIndex(ctx context.Context) error {
	status, _, err := e.do(ctx, http.MethodHead, "/"+e.index, "", nil)
	if err != nil {
		return err
	}
	if status == http.StatusOK {
		return nil
	}
	body, _ := json.Marshal(indexSettings)
	status, raw, err := e.do(ctx, http.MethodPut, "/"+e.index, "application/json", body)
	if err != nil {
		return err
	}
	// Another instance may have created it in the meantime.
	if status == http.StatusBadRequest && bytes.Contains(raw, []byte("resource_already_exists_exception")) {
		return nil
	}
	return expectOK(status, raw, "create index")
}

// Index adds or replaces documents with one _bulk request.
// refresh=wait_for makes them searchable before the call returns, so an
// admin who just saved a product can find it immediately.
func (e *Elastic) Index(ctx context.Context, docs ...Document) error {
	if len(docs) == 0 {
		return nil
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	for _, d := range docs {
		_ = enc.Encode(map[string]any{"index": map[string]any{"_index": e.index, "_id": d.ID.String()}})
		if err := enc.Encode(d); err != nil {
			return fmt.Errorf("encode document: %w", err)
		}
	}
	return e.bulk(ctx, buf.Bytes())
}

// Delete removes documents. Deleting an ID that is not indexed is not an
// error (the bulk item reports not_found, which is fine).
func (e *Elastic) Delete(ctx context.Context, ids ...uuid.UUID) error {
	if len(ids) == 0 {
		return nil
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	for _, id := range ids {
		_ = enc.Encode(map[string]any{"delete": map[string]any{"_index": e.index, "_id": id.String()}})
	}
	return e.bulk(ctx, buf.Bytes())
}

func (e *Elastic) bulk(ctx context.Context, ndjson []byte) error {
	status, raw, err := e.do(ctx, http.MethodPost, "/_bulk?refresh=wait_for", "application/x-ndjson", ndjson)
	if err != nil {
		return err
	}
	if err := expectOK(status, raw, "bulk"); err != nil {
		return err
	}
	var res struct {
		Errors bool `json:"errors"`
		Items  []map[string]struct {
			Status int `json:"status"`
			Error  any `json:"error"`
		} `json:"items"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return fmt.Errorf("decode bulk response: %w", err)
	}
	if !res.Errors {
		return nil
	}
	for _, item := range res.Items {
		for action, r := range item {
			if r.Error != nil && !(action == "delete" && r.Status == http.StatusNotFound) {
				return fmt.Errorf("bulk %s failed with status %d: %v", action, r.Status, r.Error)
			}
		}
	}
	return nil
}

// Search builds the query:
//
//	bool:
//	  must:   multi_match on name (x3) and description, fuzziness AUTO
//	  filter: category_id (exact, does not affect the score)
//
// fuzziness AUTO allows 1 typo in words of 3-5 letters and 2 typos in longer
// words, so "arbika" still finds "Arabika". operator "and" requires every
// word to match, which keeps "kopi susu" from returning every tea with milk.
func (e *Elastic) Search(ctx context.Context, q Query) (*Result, error) {
	var must any = map[string]any{"match_all": map[string]any{}}
	if text := strings.TrimSpace(q.Text); text != "" {
		must = map[string]any{"multi_match": map[string]any{
			"query":     text,
			"fields":    []string{"name^3", "description"},
			"fuzziness": "AUTO",
			"operator":  "and",
		}}
	}
	boolQuery := map[string]any{"must": must}
	if q.CategoryID != nil {
		boolQuery["filter"] = []any{map[string]any{"term": map[string]any{"category_id": q.CategoryID.String()}}}
	}
	if q.Limit <= 0 {
		q.Limit = 10
	}
	if q.Page <= 0 {
		q.Page = 1
	}
	body, _ := json.Marshal(map[string]any{
		"from":             (q.Page - 1) * q.Limit,
		"size":             q.Limit,
		"track_total_hits": true,
		"_source":          false,
		"query":            map[string]any{"bool": boolQuery},
		"sort":             sortClause(q.Sort, q.Order),
	})

	status, raw, err := e.do(ctx, http.MethodPost, "/"+e.index+"/_search", "application/json", body)
	if err != nil {
		return nil, err
	}
	if err := expectOK(status, raw, "search"); err != nil {
		return nil, err
	}
	var res struct {
		Hits struct {
			Total struct {
				Value int64 `json:"value"`
			} `json:"total"`
			Hits []struct {
				ID string `json:"_id"`
			} `json:"hits"`
		} `json:"hits"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, fmt.Errorf("decode search response: %w", err)
	}
	out := &Result{Total: res.Hits.Total.Value, IDs: make([]uuid.UUID, 0, len(res.Hits.Hits))}
	for _, h := range res.Hits.Hits {
		if id, err := uuid.Parse(h.ID); err == nil {
			out.IDs = append(out.IDs, id)
		}
	}
	return out, nil
}

// sortClause always ends with the id so that pages are stable when several
// products share a score, price or name.
func sortClause(sort, order string) []any {
	if order != "asc" {
		order = "desc"
	}
	tie := map[string]any{"id": "asc"}
	switch sort {
	case "price":
		return []any{map[string]any{"price": order}, tie}
	case "name":
		return []any{map[string]any{"name.raw": order}, tie}
	case "created_at":
		return []any{map[string]any{"created_at": order}, tie}
	default: // relevance
		return []any{"_score", map[string]any{"created_at": "desc"}, tie}
	}
}

// Count returns the number of indexed documents (0 when the index is new).
func (e *Elastic) Count(ctx context.Context) (int64, error) {
	status, raw, err := e.do(ctx, http.MethodGet, "/"+e.index+"/_count", "", nil)
	if err != nil {
		return 0, err
	}
	if status == http.StatusNotFound {
		return 0, nil
	}
	if err := expectOK(status, raw, "count"); err != nil {
		return 0, err
	}
	var res struct {
		Count int64 `json:"count"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return 0, fmt.Errorf("decode count response: %w", err)
	}
	return res.Count, nil
}

// Ping checks reachability and credentials. It bypasses the breaker so the
// health endpoint reports the real state.
func (e *Elastic) Ping(ctx context.Context) error {
	status, raw, err := e.send(ctx, http.MethodHead, "/"+e.index, "", nil)
	if err != nil {
		return err
	}
	if status == http.StatusOK || status == http.StatusNotFound {
		return nil
	}
	return expectOK(status, raw, "ping")
}

// do sends a request through the circuit breaker.
func (e *Elastic) do(ctx context.Context, method, path, contentType string, body []byte) (int, []byte, error) {
	if until := e.downUntil.Load(); until > 0 && time.Now().UnixNano() < until {
		return 0, nil, ErrUnavailable
	}
	status, raw, err := e.send(ctx, method, path, contentType, body)
	// Network errors and 5xx/429 mean the engine is struggling: open the
	// breaker. 4xx responses are our own mistakes and say nothing about its
	// health.
	if err != nil || status >= 500 || status == http.StatusTooManyRequests {
		e.downUntil.Store(time.Now().Add(e.cooldown).UnixNano())
	} else {
		e.downUntil.Store(0)
	}
	return status, raw, err
}

func (e *Elastic) send(ctx context.Context, method, path, contentType string, body []byte) (int, []byte, error) {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, e.base+path, rd)
	if err != nil {
		return 0, nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("Accept", "application/json")
	if e.username != "" {
		req.SetBasicAuth(e.username, e.password)
	}
	resp, err := e.http.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("search %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return resp.StatusCode, nil, fmt.Errorf("read search response: %w", err)
	}
	return resp.StatusCode, raw, nil
}

func expectOK(status int, raw []byte, what string) error {
	if status >= 200 && status < 300 {
		return nil
	}
	msg := string(raw)
	if len(msg) > 300 {
		msg = msg[:300] + "…"
	}
	return fmt.Errorf("search %s: status %d: %s", what, status, msg)
}
