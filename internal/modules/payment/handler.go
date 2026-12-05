package payment

import (
	"github.com/gin-gonic/gin"

	"github.com/aulansah/rombong-api/internal/middleware"
	"github.com/aulansah/rombong-api/internal/utils"
	"github.com/aulansah/rombong-api/pkg/apperror"
	"github.com/aulansah/rombong-api/pkg/response"
)

// HeaderIdempotencyKey is the request header that makes POST /payments
// safe to retry.
const HeaderIdempotencyKey = "Idempotency-Key"

type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func caller(c *gin.Context) Caller {
	return Caller{UserID: middleware.UserID(c), IsAdmin: middleware.IsAdmin(c)}
}

// Create handles POST /payments. It answers 201 for a new payment and 200
// when the same Idempotency-Key is replayed.
func (h *Handler) Create(c *gin.Context) error {
	var req CreateRequest
	if err := utils.ParseBody(c, &req); err != nil {
		return err
	}
	p, created, err := h.svc.Create(c.Request.Context(), caller(c), c.GetHeader(HeaderIdempotencyKey), req)
	if err != nil {
		return err
	}
	if created {
		return response.Created(c, "Payment created", ToResponse(p))
	}
	return response.OK(c, "Payment already exists for this Idempotency-Key", ToResponse(p))
}

// Get handles GET /payments/:id.
func (h *Handler) Get(c *gin.Context) error {
	id, err := utils.ParseUUIDParam(c, "id")
	if err != nil {
		return err
	}
	p, err := h.svc.Get(c.Request.Context(), caller(c), id)
	if err != nil {
		return err
	}
	return response.OK(c, "Payment retrieved", ToResponse(p))
}

// SimulateSuccess handles POST /payments/:id/simulate-success.
func (h *Handler) SimulateSuccess(c *gin.Context) error {
	id, err := utils.ParseUUIDParam(c, "id")
	if err != nil {
		return err
	}
	p, err := h.svc.SimulateSuccess(c.Request.Context(), caller(c), id)
	if err != nil {
		return err
	}
	return response.OK(c, "Payment successful", ToResponse(p))
}

// SimulateFailure handles POST /payments/:id/simulate-failure.
func (h *Handler) SimulateFailure(c *gin.Context) error {
	id, err := utils.ParseUUIDParam(c, "id")
	if err != nil {
		return err
	}
	p, err := h.svc.SimulateFailure(c.Request.Context(), caller(c), id)
	if err != nil {
		return err
	}
	return response.OK(c, "Payment failed", ToResponse(p))
}

// MidtransNotification handles POST /webhooks/midtrans, the HTTP
// notification Midtrans sends when a transaction changes status. It is not
// behind login: the signature_key proves the sender.
func (h *Handler) MidtransNotification(c *gin.Context) error {
	var n Notification
	if err := c.ShouldBindJSON(&n); err != nil {
		return apperror.BadRequest("Invalid notification body")
	}
	if err := h.svc.HandleNotification(c.Request.Context(), n); err != nil {
		return err
	}
	return response.OK(c, "Notification processed", nil)
}
