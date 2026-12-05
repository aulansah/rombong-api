package user

import (
	"github.com/gin-gonic/gin"

	"github.com/aulansah/rombong-api/internal/middleware"
	"github.com/aulansah/rombong-api/internal/utils"
	"github.com/aulansah/rombong-api/pkg/response"
)

// Handler translates HTTP requests into service calls. It contains no
// business rules.
type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// GetProfile handles GET /users/me.
func (h *Handler) GetProfile(c *gin.Context) error {
	u, err := h.svc.GetByID(c.Request.Context(), middleware.UserID(c))
	if err != nil {
		return err
	}
	return response.OK(c, "Profile retrieved", ToResponse(u))
}

// UpdateProfile handles PUT /users/me.
func (h *Handler) UpdateProfile(c *gin.Context) error {
	var req UpdateProfileRequest
	if err := utils.ParseBody(c, &req); err != nil {
		return err
	}
	u, err := h.svc.UpdateProfile(c.Request.Context(), middleware.UserID(c), req)
	if err != nil {
		return err
	}
	return response.OK(c, "Profile updated", ToResponse(u))
}

// ChangePassword handles PUT /users/me/password.
func (h *Handler) ChangePassword(c *gin.Context) error {
	var req ChangePasswordRequest
	if err := utils.ParseBody(c, &req); err != nil {
		return err
	}
	if err := h.svc.ChangePassword(c.Request.Context(), middleware.UserID(c), req); err != nil {
		return err
	}
	return response.OK(c, "Password changed, please log in again", nil)
}

// GetByID handles GET /users/:id (admin).
func (h *Handler) GetByID(c *gin.Context) error {
	id, err := utils.ParseUUIDParam(c, "id")
	if err != nil {
		return err
	}
	u, err := h.svc.GetByID(c.Request.Context(), id)
	if err != nil {
		return err
	}
	return response.OK(c, "User retrieved", ToResponse(u))
}

// List handles GET /users (admin).
func (h *Handler) List(c *gin.Context) error {
	p := utils.ParsePagination(c)
	users, total, err := h.svc.List(c.Request.Context(), p.Offset(), p.Limit)
	if err != nil {
		return err
	}
	return response.Paginated(c, "Users retrieved", ToResponses(users), response.NewMeta(p.Page, p.Limit, total))
}
