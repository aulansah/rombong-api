//go:build integration

package tests

import (
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Points used in the tests, relative to the store in Depok.
var (
	nearMargonda = map[string]float64{"lat": -6.3690, "lng": 106.8326} // ~5.7 km
	monas        = map[string]float64{"lat": -6.1754, "lng": 106.8272} // ~25.5 km
	bandung      = map[string]float64{"lat": -6.9175, "lng": 107.6191} // ~107 km
)

func addressBody(label string, p map[string]float64) map[string]any {
	return map[string]any{
		"label": label, "recipient_name": "Auldy", "phone": "081234567890",
		"address_line": "Jl. Margonda Raya No. 100", "city": "Depok", "postal_code": "16424",
		"latitude": p["lat"], "longitude": p["lng"],
	}
}

func createAddress(t *testing.T, token, label string, p map[string]float64) map[string]any {
	t.Helper()
	res := call(t, http.MethodPost, "/addresses", token, addressBody(label, p))
	require.Equal(t, http.StatusCreated, res.Status, res.Raw)
	return res.Data()
}

func TestAddresses(t *testing.T) {
	resetDB(t)
	customer := newCustomer(t)

	t.Run("the first address becomes the default", func(t *testing.T) {
		home := createAddress(t, customer, "Rumah", nearMargonda)
		assert.Equal(t, true, home["is_default"])
		office := createAddress(t, customer, "Kantor", monas)
		assert.Equal(t, false, office["is_default"])

		res := call(t, http.MethodPost, "/addresses/"+office["id"].(string)+"/default", customer, nil)
		require.Equal(t, http.StatusOK, res.Status, res.Raw)

		list := call(t, http.MethodGet, "/addresses", customer, nil).List()
		require.Len(t, list, 2)
		assert.Equal(t, "Kantor", list[0].(map[string]any)["label"], "default first")
		assert.Equal(t, false, list[1].(map[string]any)["is_default"], "only one default")
	})

	t.Run("deleting the default promotes another address", func(t *testing.T) {
		list := call(t, http.MethodGet, "/addresses", customer, nil).List()
		def := list[0].(map[string]any)
		res := call(t, http.MethodDelete, "/addresses/"+def["id"].(string), customer, nil)
		require.Equal(t, http.StatusOK, res.Status, res.Raw)

		list = call(t, http.MethodGet, "/addresses", customer, nil).List()
		require.Len(t, list, 1)
		assert.Equal(t, true, list[0].(map[string]any)["is_default"])
	})

	t.Run("validation and ownership", func(t *testing.T) {
		noPoint := addressBody("Rumah", map[string]float64{"lat": 0, "lng": 0})
		assert.Equal(t, http.StatusBadRequest, call(t, http.MethodPost, "/addresses", customer, noPoint).Status, "map point is required")

		bad := addressBody("Rumah", nearMargonda)
		bad["phone"] = "abc"
		assert.Equal(t, http.StatusUnprocessableEntity, call(t, http.MethodPost, "/addresses", customer, bad).Status)

		mine := call(t, http.MethodGet, "/addresses", customer, nil).List()[0].(map[string]any)["id"].(string)
		other := newCustomer(t)
		assert.Equal(t, http.StatusNotFound, call(t, http.MethodGet, "/addresses/"+mine+"/shipping", other, nil).Status)
		assert.Equal(t, http.StatusNotFound, call(t, http.MethodDelete, "/addresses/"+mine, other, nil).Status)
		assert.Empty(t, call(t, http.MethodGet, "/addresses", other, nil).List())
	})

	t.Run("shipping quote by distance", func(t *testing.T) {
		near := createAddress(t, customer, "Dekat", nearMargonda)
		res := call(t, http.MethodGet, "/addresses/"+near["id"].(string)+"/shipping", customer, nil)
		require.Equal(t, http.StatusOK, res.Status, res.Raw)
		assert.InDelta(t, 5.7, res.Data()["distance_km"], 0.6)
		assert.EqualValues(t, 8000+2500*6, res.Data()["fee"])

		far := createAddress(t, customer, "Bandung", bandung)
		res = call(t, http.MethodGet, "/addresses/"+far["id"].(string)+"/shipping", customer, nil)
		assert.Equal(t, http.StatusConflict, res.Status, "outside the delivery area")
	})
}

func TestOrderWithShipping(t *testing.T) {
	resetDB(t)
	admin := adminToken(t)
	customer := newCustomer(t)
	categoryID := createCategory(t, admin, "Minuman")
	kopi := createProduct(t, admin, categoryID, "Kopi Arabika", 85000, 10)
	addr := createAddress(t, customer, "Rumah", nearMargonda)

	res := call(t, http.MethodPost, "/orders", customer, map[string]any{
		"items":      []map[string]any{{"product_id": kopi, "quantity": 2}},
		"address_id": addr["id"],
	})
	require.Equal(t, http.StatusCreated, res.Status, res.Raw)
	o := res.Data()
	fee := float64(8000 + 2500*6)
	assert.EqualValues(t, 170000, o["subtotal"])
	assert.EqualValues(t, fee, o["shipping_fee"])
	assert.EqualValues(t, 170000+fee, o["total_amount"])
	ship := o["shipping"].(map[string]any)
	assert.Equal(t, "Auldy", ship["recipient_name"])
	assert.Contains(t, ship["address"], "Margonda")

	t.Run("the payment charges items plus shipping", func(t *testing.T) {
		pay := createPayment(t, customer, o["id"].(string), uuid.NewString())
		require.Equal(t, http.StatusCreated, pay.Status, pay.Raw)
		assert.EqualValues(t, 170000+fee, pay.Data()["amount"])
	})

	t.Run("editing the address later does not change the order", func(t *testing.T) {
		body := addressBody("Rumah", monas)
		body["address_line"] = "Jl. Medan Merdeka"
		require.Equal(t, http.StatusOK, call(t, http.MethodPut, "/addresses/"+addr["id"].(string), customer, body).Status)
		again := call(t, http.MethodGet, "/orders/"+o["id"].(string), customer, nil).Data()
		assert.Contains(t, again["shipping"].(map[string]any)["address"], "Margonda")
		assert.EqualValues(t, 170000+fee, again["total_amount"])
	})

	t.Run("someone else's address or an out-of-range one is refused", func(t *testing.T) {
		other := newCustomer(t)
		r := call(t, http.MethodPost, "/orders", other, map[string]any{
			"items": []map[string]any{{"product_id": kopi, "quantity": 1}}, "address_id": addr["id"],
		})
		assert.Equal(t, http.StatusNotFound, r.Status)

		far := createAddress(t, customer, "Bandung", bandung)
		r = call(t, http.MethodPost, "/orders", customer, map[string]any{
			"items": []map[string]any{{"product_id": kopi, "quantity": 1}}, "address_id": far["id"],
		})
		assert.Equal(t, http.StatusConflict, r.Status)
		assert.Equal(t, 8, productStock(t, kopi), "a refused order takes no stock")
	})
}

func TestAdminDashboardAndStatusFilter(t *testing.T) {
	resetDB(t)
	admin := adminToken(t)
	customer := newCustomer(t)
	categoryID := createCategory(t, admin, "Minuman")
	kopi := createProduct(t, admin, categoryID, "Kopi Arabika", 85000, 3)
	createProduct(t, admin, categoryID, "Teh", 30000, 50)

	paid := placeOrder(t, customer, kopi, 1)["id"].(string)
	pay := createPayment(t, customer, paid, uuid.NewString())
	require.Equal(t, http.StatusOK, call(t, http.MethodPost, "/payments/"+pay.Data()["id"].(string)+"/simulate-success", customer, nil).Status)
	placeOrder(t, customer, kopi, 1) // stays PENDING

	t.Run("dashboard", func(t *testing.T) {
		assert.Equal(t, http.StatusForbidden, call(t, http.MethodGet, "/admin/dashboard", customer, nil).Status)

		res := call(t, http.MethodGet, "/admin/dashboard", admin, nil)
		require.Equal(t, http.StatusOK, res.Status, res.Raw)
		d := res.Data()
		assert.EqualValues(t, 85000, d["revenue_today"])
		assert.EqualValues(t, 1, d["paid_today"])
		byStatus := d["orders_by_status"].(map[string]any)
		assert.EqualValues(t, 1, byStatus["PAID"])
		assert.EqualValues(t, 1, byStatus["PENDING"])
		days := d["last_7_days"].([]any)
		require.Len(t, days, 7)
		loc, _ := time.LoadLocation("Asia/Jakarta")
		assert.Equal(t, time.Now().In(loc).Format("2006-01-02"), days[6].(map[string]any)["date"])
		low := d["low_stock"].([]any)
		require.Len(t, low, 1)
		assert.Equal(t, "Kopi Arabika", low[0].(map[string]any)["name"])
		assert.EqualValues(t, 1, d["customers"])
	})

	t.Run("orders can be filtered by status", func(t *testing.T) {
		res := call(t, http.MethodGet, "/orders?status=PAID", admin, nil)
		require.Equal(t, http.StatusOK, res.Status, res.Raw)
		require.Len(t, res.List(), 1)
		assert.Equal(t, paid, res.List()[0].(map[string]any)["id"])
		assert.Equal(t, http.StatusBadRequest, call(t, http.MethodGet, "/orders?status=LOST", admin, nil).Status)
	})
}
