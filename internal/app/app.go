// Package app is the composition root: it wires repositories, services and
// handlers together and builds the Gin engine.
//
// Dependency injection is done by hand with constructors. For a project of
// this size that is easier to read and debug than a DI framework, and the
// compiler checks every dependency.
package app

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/aulansah/rombong-api/docs"
	"github.com/aulansah/rombong-api/internal/cache"
	"github.com/aulansah/rombong-api/internal/config"
	"github.com/aulansah/rombong-api/internal/database"
	"github.com/aulansah/rombong-api/internal/middleware"
	"github.com/aulansah/rombong-api/internal/modules/address"
	"github.com/aulansah/rombong-api/internal/modules/auth"
	"github.com/aulansah/rombong-api/internal/modules/cart"
	"github.com/aulansah/rombong-api/internal/modules/category"
	"github.com/aulansah/rombong-api/internal/modules/dashboard"
	"github.com/aulansah/rombong-api/internal/modules/order"
	"github.com/aulansah/rombong-api/internal/modules/payment"
	"github.com/aulansah/rombong-api/internal/modules/product"
	"github.com/aulansah/rombong-api/internal/modules/user"
	"github.com/aulansah/rombong-api/internal/routes"
	"github.com/aulansah/rombong-api/internal/search"
	"github.com/aulansah/rombong-api/pkg/response"
	"github.com/aulansah/rombong-api/pkg/token"
)

// Deps are the infrastructure dependencies created in main (or in tests).
type Deps struct {
	Config *config.Config
	DB     *gorm.DB
	Cache  cache.Cache
	// Search is the product search engine; nil means SEARCH_ENGINE=sql.
	Search search.Engine
	Log    *zap.Logger
}

// App bundles the HTTP application with the services that main needs
// directly (for example to seed the admin account).
type App struct {
	// Router is the Gin engine. It implements http.Handler, so main serves
	// it with net/http and tests call Router.ServeHTTP directly.
	Router *gin.Engine
	Auth   *auth.Service
	// Products is used by main to prepare the search index at startup.
	Products *product.Service
}

// New builds the fully wired application.
func New(d Deps) *App {
	cfg := d.Config
	if d.Search == nil {
		d.Search = search.Noop{}
	}

	// Infrastructure helpers
	txManager := database.NewTxManager(d.DB)
	tokens := token.NewManager(cfg.JWT.Secret, cfg.JWT.AccessTTL, cfg.App.Name)

	// Repositories
	userRepo := user.NewRepository(d.DB)
	tokenRepo := auth.NewRepository(d.DB)
	categoryRepo := category.NewRepository(d.DB)
	productRepo := product.NewRepository(d.DB)
	cartRepo := cart.NewRepository(d.DB)
	orderRepo := order.NewRepository(d.DB)
	paymentRepo := payment.NewRepository(d.DB)
	addressRepo := address.NewRepository(d.DB)

	// Services
	authSvc := auth.NewService(userRepo, tokenRepo, tokens, cfg.JWT.RefreshTTL, cfg.App.BcryptCost)
	userSvc := user.NewService(userRepo, tokenRepo, txManager, cfg.App.BcryptCost)
	categorySvc := category.NewService(categoryRepo)
	productSvc := product.NewService(productRepo, categorySvc, d.Cache, d.Search, d.Log, cfg.Cache.ProductTTL, cfg.Cache.ProductListTTL)
	cartSvc := cart.NewService(cartRepo, productRepo)
	sh := cfg.Shipping
	addressSvc := address.NewService(addressRepo, txManager, address.Shipping{
		StoreLat: sh.StoreLat, StoreLng: sh.StoreLng, BaseFee: sh.BaseFee, PerKm: sh.PerKm, MaxDistanceKm: sh.MaxDistanceKm,
	})
	orderSvc := order.NewService(orderRepo, cartRepo, productRepo, productSvc, txManager, addressSvc)
	storeTZ, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		storeTZ = time.UTC
	}
	dashboardSvc := dashboard.NewService(d.DB, storeTZ)
	var gateway payment.Gateway
	if cfg.Payment.Provider == payment.ProviderMidtrans {
		m := cfg.Payment.Midtrans
		gateway = payment.NewMidtrans(m.ServerKey, m.Production, m.BaseURL)
	}
	paymentSvc := payment.NewService(paymentRepo, orderRepo, txManager, cfg.Payment.Expiry, gateway)

	if cfg.App.Env == "production" {
		gin.SetMode(gin.ReleaseMode)
	}
	r := gin.New()
	r.HandleMethodNotAllowed = false
	// Read the client IP from X-Forwarded-For only when the request comes
	// from a private network address, i.e. a load balancer in front of the
	// API (Render, Docker). Otherwise a client could fake its IP and dodge
	// the rate limiter.
	_ = r.SetTrustedProxies([]string{"127.0.0.1", "::1", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"})

	// Global middleware. Order matters: the request ID must exist before
	// anything logs, and recover must wrap everything that can panic.
	r.Use(middleware.RequestID())
	r.Use(middleware.RequestLogger(d.Log))
	r.Use(middleware.Recover(d.Log))
	r.Use(cors.New(cors.Config{
		AllowOrigins:  splitOrigins(cfg.CORS.AllowOrigins),
		AllowMethods:  []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowHeaders:  []string{"Origin", "Content-Type", "Accept", "Authorization", "Idempotency-Key", "X-Request-ID"},
		ExposeHeaders: []string{"X-Request-ID"},
		MaxAge:        12 * time.Hour,
	}))

	r.GET("/health", healthHandler(d))
	registerDocs(r)

	if cfg.RateLimit.Enabled {
		r.Use(middleware.RateLimit(d.Cache, cfg.RateLimit.Max, cfg.RateLimit.Window, d.Log))
	}

	routes.Register(r, routes.Handlers{
		Auth:      auth.NewHandler(authSvc),
		User:      user.NewHandler(userSvc),
		Category:  category.NewHandler(categorySvc),
		Product:   product.NewHandler(productSvc),
		Cart:      cart.NewHandler(cartSvc),
		Order:     order.NewHandler(orderSvc),
		Payment:   payment.NewHandler(paymentSvc),
		Address:   address.NewHandler(addressSvc),
		Dashboard: dashboard.NewHandler(dashboardSvc),
	}, middleware.Auth(tokens))

	// Anything that did not match a route.
	r.NoRoute(response.NotFound)

	return &App{Router: r, Auth: authSvc, Products: productSvc}
}

// healthHandler reports dependency status for Docker/Kubernetes probes.
// The database down means the service is unhealthy (503). Redis or the
// search engine down only degrades it: the API keeps working without the
// cache, and searches fall back to SQL.
func healthHandler(d Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()

		dbStatus, redisStatus := "up", "up"
		status, code := "ok", http.StatusOK

		if sqlDB, err := d.DB.DB(); err != nil || sqlDB.PingContext(ctx) != nil {
			dbStatus, status, code = "down", "unavailable", http.StatusServiceUnavailable
		}
		if err := d.Cache.Ping(ctx); err != nil {
			redisStatus = "down"
			if status == "ok" {
				status = "degraded"
			}
		}

		searchStatus := "disabled"
		if d.Search.Enabled() {
			searchStatus = "up"
			if err := d.Search.Ping(ctx); err != nil {
				searchStatus = "down"
				if status == "ok" {
					status = "degraded"
				}
			}
		}

		c.JSON(code, gin.H{"status": status, "database": dbStatus, "redis": redisStatus, "search": searchStatus})
	}
}

// registerDocs serves the OpenAPI document and a Swagger UI page at /docs.
func registerDocs(r *gin.Engine) {
	r.GET("/docs/openapi.yaml", func(c *gin.Context) {
		c.Data(http.StatusOK, "application/yaml; charset=utf-8", docs.OpenAPI)
	})
	r.GET("/docs", func(c *gin.Context) {
		c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(strings.TrimSpace(docs.SwaggerUI)))
	})
}

// splitOrigins turns "http://a,http://b" into a list for the CORS middleware.
func splitOrigins(raw string) []string {
	var out []string
	for _, o := range strings.Split(raw, ",") {
		if o = strings.TrimSpace(o); o != "" {
			out = append(out, o)
		}
	}
	return out
}
