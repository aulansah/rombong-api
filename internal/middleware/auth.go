// Package middleware contains the cross-cutting HTTP concerns:
// authentication, authorization, request logging and rate limiting.
package middleware

import (
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/aulansah/rombong-api/pkg/apperror"
	"github.com/aulansah/rombong-api/pkg/response"
	"github.com/aulansah/rombong-api/pkg/token"
)

const (
	RoleAdmin    = "admin"
	RoleCustomer = "customer"

	keyUserID = "user_id"
	keyRole   = "role"
)

// Auth verifies the Bearer access token and stores the caller's identity in
// the Gin context. Missing or invalid tokens produce 401.
func Auth(tokens *token.Manager) gin.HandlerFunc {
	return func(c *gin.Context) {
		scheme, value, found := strings.Cut(c.GetHeader("Authorization"), " ")
		if !found || !strings.EqualFold(scheme, "Bearer") || strings.TrimSpace(value) == "" {
			response.Error(c, apperror.Unauthorized("Missing or malformed Authorization header"))
			return
		}

		claims, err := tokens.Parse(strings.TrimSpace(value))
		if err != nil {
			response.Error(c, apperror.Unauthorized("Invalid or expired token"))
			return
		}
		userID, err := claims.UserID()
		if err != nil {
			response.Error(c, apperror.Unauthorized("Invalid or expired token"))
			return
		}

		c.Set(keyUserID, userID)
		c.Set(keyRole, claims.Role)
		c.Next()
	}
}

// RequireRole allows the request only when the authenticated user has one of
// the given roles. It must run after Auth. A valid token with the wrong role
// produces 403, which is different from 401 (no valid identity at all).
func RequireRole(roles ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		current := Role(c)
		for _, r := range roles {
			if current == r {
				c.Next()
				return
			}
		}
		response.Error(c, apperror.Forbidden("You do not have permission to access this resource"))
	}
}

// UserID returns the authenticated user's ID.
func UserID(c *gin.Context) uuid.UUID {
	id, _ := c.Get(keyUserID)
	uid, _ := id.(uuid.UUID)
	return uid
}

// Role returns the authenticated user's role.
func Role(c *gin.Context) string { return c.GetString(keyRole) }

// IsAdmin reports whether the authenticated user is an admin.
func IsAdmin(c *gin.Context) bool { return Role(c) == RoleAdmin }
