package auth

import (
	"github.com/gin-gonic/gin"

	"github.com/aulansah/rombong-api/internal/middleware"
	"github.com/aulansah/rombong-api/internal/modules/user"
	"github.com/aulansah/rombong-api/internal/utils"
	"github.com/aulansah/rombong-api/pkg/response"
)

type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// Register handles POST /auth/register.
func (h *Handler) Register(c *gin.Context) error {
	var req RegisterRequest
	if err := utils.ParseBody(c, &req); err != nil {
		return err
	}
	u, err := h.svc.Register(c.Request.Context(), req)
	if err != nil {
		return err
	}
	return response.Created(c, "Registration successful", user.ToResponse(u))
}

// Login handles POST /auth/login.
func (h *Handler) Login(c *gin.Context) error {
	var req LoginRequest
	if err := utils.ParseBody(c, &req); err != nil {
		return err
	}
	res, err := h.svc.Login(c.Request.Context(), req)
	if err != nil {
		return err
	}
	return response.OK(c, "Login successful", res)
}

// Refresh handles POST /auth/refresh.
func (h *Handler) Refresh(c *gin.Context) error {
	var req RefreshRequest
	if err := utils.ParseBody(c, &req); err != nil {
		return err
	}
	res, err := h.svc.Refresh(c.Request.Context(), req)
	if err != nil {
		return err
	}
	return response.OK(c, "Token refreshed", res)
}

// Logout handles POST /auth/logout.
func (h *Handler) Logout(c *gin.Context) error {
	var req RefreshRequest
	if err := utils.ParseBody(c, &req); err != nil {
		return err
	}
	if err := h.svc.Logout(c.Request.Context(), middleware.UserID(c), req); err != nil {
		return err
	}
	return response.OK(c, "Logout successful", nil)
}
