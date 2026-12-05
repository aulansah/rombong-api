package order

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

// Create handles POST /orders. With no body the order is built from the
// server-side cart; with {"items": [...]} it is a "Buy now" order.
func (h *Handler) Create(c *gin.Context) error {
	var req CreateRequest
	if err := utils.ParseOptionalBody(c, &req); err != nil {
		return err
	}
	o, err := h.svc.Create(c.Request.Context(), middleware.UserID(c), req)
	if err != nil {
		return err
	}
	return response.Created(c, "Order created", ToResponse(o))
}

// List handles GET /orders?status=PAID (status optional).
func (h *Handler) List(c *gin.Context) error {
	p := utils.ParsePagination(c)
	orders, total, err := h.svc.List(c.Request.Context(), middleware.UserID(c), middleware.IsAdmin(c), c.Query("status"), p.Offset(), p.Limit)
	if err != nil {
		return err
	}
	return response.Paginated(c, "Orders retrieved", ToResponses(orders), response.NewMeta(p.Page, p.Limit, total))
}

// Get handles GET /orders/:id.
func (h *Handler) Get(c *gin.Context) error {
	id, err := utils.ParseUUIDParam(c, "id")
	if err != nil {
		return err
	}
	o, err := h.svc.Get(c.Request.Context(), middleware.UserID(c), middleware.IsAdmin(c), id)
	if err != nil {
		return err
	}
	return response.OK(c, "Order retrieved", ToResponse(o))
}

// Cancel handles POST /orders/:id/cancel.
func (h *Handler) Cancel(c *gin.Context) error {
	id, err := utils.ParseUUIDParam(c, "id")
	if err != nil {
		return err
	}
	o, err := h.svc.Cancel(c.Request.Context(), middleware.UserID(c), middleware.IsAdmin(c), id)
	if err != nil {
		return err
	}
	return response.OK(c, "Order cancelled", ToResponse(o))
}

// UpdateStatus handles PATCH /orders/:id/status (admin).
func (h *Handler) UpdateStatus(c *gin.Context) error {
	id, err := utils.ParseUUIDParam(c, "id")
	if err != nil {
		return err
	}
	var req UpdateStatusRequest
	if err := utils.ParseBody(c, &req); err != nil {
		return err
	}
	o, err := h.svc.UpdateStatus(c.Request.Context(), middleware.UserID(c), id, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Order status updated", ToResponse(o))
}

// Complete handles POST /orders/:id/complete: the buyer confirms receipt.
func (h *Handler) Complete(c *gin.Context) error {
	id, err := utils.ParseUUIDParam(c, "id")
	if err != nil {
		return err
	}
	o, err := h.svc.Complete(c.Request.Context(), middleware.UserID(c), id)
	if err != nil {
		return err
	}
	return response.OK(c, "Order completed", ToResponse(o))
}
