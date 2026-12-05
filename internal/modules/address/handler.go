package address

import (
	"github.com/gin-gonic/gin"

	"github.com/aulansah/rombong-api/internal/middleware"
	"github.com/aulansah/rombong-api/internal/utils"
	"github.com/aulansah/rombong-api/pkg/response"
)

type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// List handles GET /addresses (default first).
func (h *Handler) List(c *gin.Context) error {
	list, err := h.svc.List(c.Request.Context(), middleware.UserID(c))
	if err != nil {
		return err
	}
	out := make([]Response, 0, len(list))
	for i := range list {
		out = append(out, ToResponse(&list[i]))
	}
	return response.OK(c, "Addresses retrieved", out)
}

// Create handles POST /addresses.
func (h *Handler) Create(c *gin.Context) error {
	var req Request
	if err := utils.ParseBody(c, &req); err != nil {
		return err
	}
	a, err := h.svc.Create(c.Request.Context(), middleware.UserID(c), req)
	if err != nil {
		return err
	}
	return response.Created(c, "Address created", ToResponse(a))
}

// Update handles PUT /addresses/:id.
func (h *Handler) Update(c *gin.Context) error {
	id, err := utils.ParseUUIDParam(c, "id")
	if err != nil {
		return err
	}
	var req Request
	if err := utils.ParseBody(c, &req); err != nil {
		return err
	}
	a, err := h.svc.Update(c.Request.Context(), middleware.UserID(c), id, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Address updated", ToResponse(a))
}

// SetDefault handles POST /addresses/:id/default.
func (h *Handler) SetDefault(c *gin.Context) error {
	id, err := utils.ParseUUIDParam(c, "id")
	if err != nil {
		return err
	}
	a, err := h.svc.SetDefault(c.Request.Context(), middleware.UserID(c), id)
	if err != nil {
		return err
	}
	return response.OK(c, "Default address updated", ToResponse(a))
}

// Delete handles DELETE /addresses/:id.
func (h *Handler) Delete(c *gin.Context) error {
	id, err := utils.ParseUUIDParam(c, "id")
	if err != nil {
		return err
	}
	if err := h.svc.Delete(c.Request.Context(), middleware.UserID(c), id); err != nil {
		return err
	}
	return response.OK(c, "Address deleted", nil)
}

// Quote handles GET /addresses/:id/shipping: distance and fee from the store.
func (h *Handler) Quote(c *gin.Context) error {
	id, err := utils.ParseUUIDParam(c, "id")
	if err != nil {
		return err
	}
	_, q, err := h.svc.Quote(c.Request.Context(), middleware.UserID(c), id)
	if err != nil {
		return err
	}
	return response.OK(c, "Shipping quote", q)
}
