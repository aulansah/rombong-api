// Package routes maps URLs to handlers and attaches the access rules.
// Reading this file should be enough to know who can call what.
package routes

import (
	"github.com/gin-gonic/gin"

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
	"github.com/aulansah/rombong-api/pkg/response"
)

// H is a short alias so the route table below stays readable.
var H = response.Handle

// Handlers groups every module handler.
type Handlers struct {
	Auth      *auth.Handler
	User      *user.Handler
	Category  *category.Handler
	Product   *product.Handler
	Cart      *cart.Handler
	Order     *order.Handler
	Payment   *payment.Handler
	Address   *address.Handler
	Dashboard *dashboard.Handler
}

// Register mounts all /api/v1 routes.
// authn verifies the access token; admin additionally requires the admin role.
func Register(r *gin.Engine, h Handlers, authn gin.HandlerFunc) {
	admin := middleware.RequireRole(middleware.RoleAdmin)
	v1 := r.Group("/api/v1")

	// Authentication
	a := v1.Group("/auth")
	a.POST("/register", H(h.Auth.Register))
	a.POST("/login", H(h.Auth.Login))
	a.POST("/refresh", H(h.Auth.Refresh))
	a.POST("/logout", authn, H(h.Auth.Logout))

	// Users. "/me" routes are registered before "/:id" so "me" is never
	// parsed as an ID.
	u := v1.Group("/users", authn)
	u.GET("/me", H(h.User.GetProfile))
	u.PUT("/me", H(h.User.UpdateProfile))
	u.PUT("/me/password", H(h.User.ChangePassword))
	u.GET("", admin, H(h.User.List))
	u.GET("/:id", admin, H(h.User.GetByID))

	// Categories: public reads, admin writes.
	c := v1.Group("/categories")
	c.GET("", H(h.Category.List))
	c.GET("/:id", H(h.Category.Get))
	c.POST("", authn, admin, H(h.Category.Create))
	c.PUT("/:id", authn, admin, H(h.Category.Update))
	c.DELETE("/:id", authn, admin, H(h.Category.Delete))

	// Products: public reads, admin writes.
	p := v1.Group("/products")
	p.GET("", H(h.Product.List))
	p.GET("/:id", H(h.Product.Get))
	p.POST("", authn, admin, H(h.Product.Create))
	p.PUT("/:id", authn, admin, H(h.Product.Update))
	p.PATCH("/:id/stock", authn, admin, H(h.Product.UpdateStock))
	p.DELETE("/:id", authn, admin, H(h.Product.Delete))

	// Cart
	ct := v1.Group("/cart", authn)
	ct.GET("", H(h.Cart.Get))
	ct.DELETE("", H(h.Cart.Clear))
	ct.POST("/items", H(h.Cart.AddItem))
	ct.PUT("/items/:id", H(h.Cart.UpdateItem))
	ct.DELETE("/items/:id", H(h.Cart.RemoveItem))

	// Orders. Ownership is enforced in the service layer.
	o := v1.Group("/orders", authn)
	o.POST("", H(h.Order.Create))
	o.GET("", H(h.Order.List))
	o.GET("/:id", H(h.Order.Get))
	o.POST("/:id/cancel", H(h.Order.Cancel))
	o.POST("/:id/complete", H(h.Order.Complete))
	o.PATCH("/:id/status", admin, H(h.Order.UpdateStatus))

	// Saved delivery addresses (own addresses only).
	ad := v1.Group("/addresses", authn)
	ad.GET("", H(h.Address.List))
	ad.POST("", H(h.Address.Create))
	ad.PUT("/:id", H(h.Address.Update))
	ad.DELETE("/:id", H(h.Address.Delete))
	ad.POST("/:id/default", H(h.Address.SetDefault))
	ad.GET("/:id/shipping", H(h.Address.Quote))

	// Admin dashboard.
	v1.GET("/admin/dashboard", authn, admin, H(h.Dashboard.Get))
	v1.POST("/admin/search/reindex", authn, admin, H(h.Product.Reindex))

	// Payment gateway webhook: authenticated by signature, not by login.
	v1.POST("/webhooks/midtrans", H(h.Payment.MidtransNotification))

	// Payments
	pay := v1.Group("/payments", authn)
	pay.POST("", H(h.Payment.Create))
	pay.GET("/:id", H(h.Payment.Get))
	pay.POST("/:id/simulate-success", H(h.Payment.SimulateSuccess))
	pay.POST("/:id/simulate-failure", H(h.Payment.SimulateFailure))
}
