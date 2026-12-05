package product

import (
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/aulansah/rombong-api/internal/utils"
	"github.com/aulansah/rombong-api/pkg/apperror"
	"github.com/aulansah/rombong-api/pkg/response"
)

type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// Create handles POST /products (admin).
func (h *Handler) Create(c *gin.Context) error {
	var req SaveRequest
	if err := utils.ParseBody(c, &req); err != nil {
		return err
	}
	p, err := h.svc.Create(c.Request.Context(), req)
	if err != nil {
		return err
	}
	return response.Created(c, "Product created", p)
}

// List handles GET /products with search, filter, sorting and pagination.
func (h *Handler) List(c *gin.Context) error {
	p := utils.ParsePagination(c)
	filter := ListFilter{
		Search: c.Query("search"),
		Sort:   c.Query("sort"),
		Order:  c.Query("order"),
		Page:   p.Page,
		Limit:  p.Limit,
	}
	if raw := c.Query("category_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			return apperror.BadRequest("Invalid category_id: must be a UUID")
		}
		filter.CategoryID = &id
	}

	result, err := h.svc.List(c.Request.Context(), filter)
	if err != nil {
		return err
	}
	return response.Paginated(c, "Products retrieved", result.Items, response.NewMeta(p.Page, p.Limit, result.Total))
}

// Get handles GET /products/:id.
func (h *Handler) Get(c *gin.Context) error {
	id, err := utils.ParseUUIDParam(c, "id")
	if err != nil {
		return err
	}
	p, err := h.svc.Get(c.Request.Context(), id)
	if err != nil {
		return err
	}
	return response.OK(c, "Product retrieved", p)
}

// Update handles PUT /products/:id (admin).
func (h *Handler) Update(c *gin.Context) error {
	id, err := utils.ParseUUIDParam(c, "id")
	if err != nil {
		return err
	}
	var req SaveRequest
	if err := utils.ParseBody(c, &req); err != nil {
		return err
	}
	p, err := h.svc.Update(c.Request.Context(), id, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Product updated", p)
}

// UpdateStock handles PATCH /products/:id/stock (admin).
func (h *Handler) UpdateStock(c *gin.Context) error {
	id, err := utils.ParseUUIDParam(c, "id")
	if err != nil {
		return err
	}
	var req StockRequest
	if err := utils.ParseBody(c, &req); err != nil {
		return err
	}
	p, err := h.svc.UpdateStock(c.Request.Context(), id, req)
	if err != nil {
		return err
	}
	return response.OK(c, "Stock updated", p)
}

// Delete handles DELETE /products/:id (admin).
func (h *Handler) Delete(c *gin.Context) error {
	id, err := utils.ParseUUIDParam(c, "id")
	if err != nil {
		return err
	}
	if err := h.svc.Delete(c.Request.Context(), id); err != nil {
		return err
	}
	return response.NoContent(c)
}

// Reindex handles POST /admin/search/reindex (admin). It rebuilds the search
// index from SQL Server.
func (h *Handler) Reindex(c *gin.Context) error {
	n, err := h.svc.Reindex(c.Request.Context())
	if err != nil {
		return err
	}
	return response.OK(c, "Search index rebuilt", gin.H{"indexed": n})
}
