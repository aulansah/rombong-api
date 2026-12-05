// Package response standardizes every JSON body the API returns.
package response

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/aulansah/rombong-api/pkg/apperror"
)

// Envelope is the success response format.
type Envelope struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
	Data    any    `json:"data"`
	Meta    any    `json:"meta"`
}

// Meta carries pagination information for list endpoints.
type Meta struct {
	Page       int   `json:"page"`
	Limit      int   `json:"limit"`
	TotalItems int64 `json:"total_items"`
	TotalPages int   `json:"total_pages"`
}

// NewMeta computes the page count for a list response.
func NewMeta(page, limit int, total int64) Meta {
	pages := 0
	if limit > 0 {
		pages = int((total + int64(limit) - 1) / int64(limit))
	}
	return Meta{Page: page, Limit: limit, TotalItems: total, TotalPages: pages}
}

// ErrorBody is the "error" object of an error response.
type ErrorBody struct {
	Code    string                `json:"code"`
	Details []apperror.FieldError `json:"details,omitempty"`
}

// ErrorEnvelope is the error response format.
type ErrorEnvelope struct {
	Success   bool      `json:"success"`
	Message   string    `json:"message"`
	Error     ErrorBody `json:"error"`
	RequestID string    `json:"request_id,omitempty"`
}

// HandlerFunc is a Gin handler that returns an error instead of writing
// the error response itself. Handlers stay short ("return err"), and Handle
// turns the error into the JSON error format in one place.
type HandlerFunc func(c *gin.Context) error

// Handle adapts a HandlerFunc to gin.HandlerFunc.
func Handle(fn HandlerFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		if err := fn(c); err != nil {
			Error(c, err)
		}
	}
}

func OK(c *gin.Context, message string, data any) error {
	c.JSON(http.StatusOK, Envelope{Success: true, Message: message, Data: data})
	return nil
}

func Created(c *gin.Context, message string, data any) error {
	c.JSON(http.StatusCreated, Envelope{Success: true, Message: message, Data: data})
	return nil
}

func Paginated(c *gin.Context, message string, data any, meta Meta) error {
	c.JSON(http.StatusOK, Envelope{Success: true, Message: message, Data: data, Meta: meta})
	return nil
}

func NoContent(c *gin.Context) error {
	c.Status(http.StatusNoContent)
	return nil
}

// RequestIDKey is where the RequestID middleware stores the correlation ID.
const RequestIDKey = "request_id"

// RequestID returns the correlation ID of the current request.
func RequestID(c *gin.Context) string { return c.GetString(RequestIDKey) }

// Error is the single place where errors become HTTP responses. Unknown
// errors are reported as a generic 500 so internal details (SQL, stack
// traces) never reach the client; the real error is attached to the context
// for the request logger.
func Error(c *gin.Context, err error) {
	var appErr *apperror.AppError
	if !errors.As(err, &appErr) {
		appErr = apperror.Internal(err)
	}
	_ = c.Error(err)
	c.AbortWithStatusJSON(appErr.Status, ErrorEnvelope{
		Success:   false,
		Message:   appErr.Message,
		Error:     ErrorBody{Code: appErr.Code, Details: appErr.Details},
		RequestID: RequestID(c),
	})
}

// NotFound answers routes that do not exist, in the same JSON format.
func NotFound(c *gin.Context) {
	Error(c, apperror.New(http.StatusNotFound, apperror.CodeNotFound, "Route not found"))
}
