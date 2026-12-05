//go:build integration

package tests

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// resetSearchIndex drops the test index and lets the API recreate it, so
// documents left behind by other tests (whose rows resetDB deleted with
// plain SQL) do not show up here.
func resetSearchIndex(t *testing.T) {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodDelete, testSearchURL+"/"+testSearchIndex, nil)
	require.NoError(t, err)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	_ = resp.Body.Close()
	require.Contains(t, []int{http.StatusOK, http.StatusNotFound}, resp.StatusCode)
	testApp.Products.PrepareSearch(context.Background())
}

func searchNames(t *testing.T, query string) ([]string, float64) {
	t.Helper()
	res := call(t, http.MethodGet, "/products?"+query, "", nil)
	require.Equal(t, http.StatusOK, res.Status, res.Raw)
	var names []string
	for _, item := range res.List() {
		names = append(names, item.(map[string]any)["name"].(string))
	}
	meta := res.Body["meta"].(map[string]any)
	return names, meta["total_items"].(float64)
}

func TestSearchEngine(t *testing.T) {
	if testSearchURL == "" {
		t.Skip("TEST_SEARCH_URL not set")
	}
	resetDB(t)
	resetSearchIndex(t)
	admin := adminToken(t)
	drinks := createCategory(t, admin, "Minuman")
	snacks := createCategory(t, admin, "Camilan")
	arabika := createProduct(t, admin, drinks, "Kopi Arabika Gayo 250g", 85000, 10)
	createProduct(t, admin, drinks, "Teh Hijau Melati 100g", 30000, 20)
	createProduct(t, admin, snacks, "Keripik Kopi Robusta", 15000, 5)

	t.Run("typo tolerant", func(t *testing.T) {
		names, total := searchNames(t, "search=kopi+arbika")
		require.NotEmpty(t, names)
		assert.Equal(t, "Kopi Arabika Gayo 250g", names[0])
		assert.EqualValues(t, 1, total)
	})

	t.Run("category filter", func(t *testing.T) {
		names, _ := searchNames(t, "search=kopi&category_id="+snacks)
		assert.Equal(t, []string{"Keripik Kopi Robusta"}, names)
	})

	t.Run("price sort", func(t *testing.T) {
		names, _ := searchNames(t, "search=kopi&sort=price&order=asc")
		assert.Equal(t, []string{"Keripik Kopi Robusta", "Kopi Arabika Gayo 250g"}, names)
	})

	t.Run("stock comes from SQL Server after checkout", func(t *testing.T) {
		customer := newCustomer(t)
		placeOrder(t, customer, arabika, 3)
		res := call(t, http.MethodGet, "/products?search=arabika", "", nil)
		require.Equal(t, http.StatusOK, res.Status, res.Raw)
		assert.EqualValues(t, 7, res.List()[0].(map[string]any)["stock"])
	})

	t.Run("deleted products disappear", func(t *testing.T) {
		require.Equal(t, http.StatusNoContent, call(t, http.MethodDelete, "/products/"+arabika, admin, nil).Status)
		names, _ := searchNames(t, "search=arabika")
		assert.Empty(t, names)
	})

	t.Run("reindex", func(t *testing.T) {
		res := call(t, http.MethodPost, "/admin/search/reindex", admin, nil)
		require.Equal(t, http.StatusOK, res.Status, res.Raw)
		assert.EqualValues(t, 2, res.Data()["indexed"])

		customer := newCustomer(t)
		assert.Equal(t, http.StatusForbidden, call(t, http.MethodPost, "/admin/search/reindex", customer, nil).Status)
	})
}
