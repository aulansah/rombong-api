package app_test

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"
	"gorm.io/driver/sqlserver"
	"gorm.io/gorm"

	"github.com/aulansah/rombong-api/internal/app"
	"github.com/aulansah/rombong-api/internal/cache"
	"github.com/aulansah/rombong-api/internal/config"
)

// TestRoutes builds the real router without a database server (GORM in
// dry-run mode) and checks routing, auth, the error format and CORS.
func TestRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlserver.Open("sqlserver://sa:x@localhost:1?database=x"), &gorm.Config{DryRun: true, DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	mr := miniredis.RunT(t)
	cfg := &config.Config{App: config.AppConfig{Name: "t", Env: "test", BcryptCost: 4},
		JWT:  config.JWTConfig{Secret: strings.Repeat("x", 40), AccessTTL: time.Minute, RefreshTTL: time.Hour},
		CORS: config.CORSConfig{AllowOrigins: "http://localhost:5173"}, Cache: config.CacheConfig{ProductTTL: time.Minute, ProductListTTL: time.Minute},
		Payment: config.PaymentConfig{Expiry: time.Minute}}
	a := app.New(app.Deps{Config: cfg, DB: db, Cache: cache.NewRedisFromClient(redis.NewClient(&redis.Options{Addr: mr.Addr()})), Log: zap.NewNop()})
	do := func(method, path string, hdr map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		a.Router.ServeHTTP(rec, req)
		return rec
	}
	for _, c := range []struct {
		m, p string
		want int
	}{
		{"GET", "/api/v1/orders", 401}, {"POST", "/api/v1/orders", 401}, {"GET", "/api/v1/users/me", 401},
		{"GET", "/api/v1/cart", 401}, {"GET", "/api/v1/admin/dashboard", 401}, {"GET", "/api/v1/addresses/abc/shipping", 401},
		{"GET", "/nope", 404}, {"GET", "/docs", 200}, {"GET", "/docs/openapi.yaml", 200},
		{"POST", "/api/v1/auth/login", 400},
	} {
		rec := do(c.m, c.p, nil)
		if rec.Code != c.want {
			t.Errorf("%s %s = %d want %d body=%s", c.m, c.p, rec.Code, c.want, rec.Body.String())
		}
		if c.want >= 400 && !strings.Contains(rec.Body.String(), `"success":false`) {
			t.Errorf("%s %s body %s", c.m, c.p, rec.Body.String())
		}
	}
	rec := do("OPTIONS", "/api/v1/orders", map[string]string{"Origin": "http://localhost:5173", "Access-Control-Request-Method": "POST", "Access-Control-Request-Headers": "authorization,idempotency-key,content-type"})
	if rec.Code != 204 || rec.Header().Get("Access-Control-Allow-Origin") != "http://localhost:5173" {
		t.Errorf("preflight %d %v", rec.Code, rec.Header())
	}
}
