// Package dashboard computes the numbers shown on the admin dashboard.
package dashboard

import (
	"context"
	"time"
	_ "time/tzdata" // the container image has no zoneinfo

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/aulansah/rombong-api/pkg/apperror"
	"github.com/aulansah/rombong-api/pkg/response"
)

// LowStockThreshold is the stock level at which a product needs attention.
const LowStockThreshold = 5

// Summary is the body of GET /admin/dashboard.
type Summary struct {
	// Revenue and order count of payments that succeeded today (store time).
	RevenueToday int64 `json:"revenue_today"`
	PaidToday    int64 `json:"paid_today"`
	// Orders per status, e.g. {"PAID": 3}: PAID ones are waiting to be processed.
	OrdersByStatus map[string]int64 `json:"orders_by_status"`
	// Revenue of the last 7 days, oldest first, for a small chart.
	Last7Days []DayRevenue `json:"last_7_days"`
	LowStock  []LowStock   `json:"low_stock"`
	Customers int64        `json:"customers"`
}

type DayRevenue struct {
	Date    string `json:"date"` // YYYY-MM-DD, store time
	Revenue int64  `json:"revenue"`
	Orders  int64  `json:"orders"`
}

type LowStock struct {
	ID    uuid.UUID `json:"id"`
	Name  string    `json:"name"`
	Stock int       `json:"stock"`
}

// Service reads aggregates straight from the database. The queries are
// small and indexed; at this scale caching them is not needed.
type Service struct {
	db  *gorm.DB
	loc *time.Location
}

// NewService uses the store's time zone so "today" matches the seller's day.
func NewService(db *gorm.DB, loc *time.Location) *Service {
	if loc == nil {
		loc = time.UTC
	}
	return &Service{db: db, loc: loc}
}

func (s *Service) Summary(ctx context.Context, now time.Time) (*Summary, error) {
	db := s.db.WithContext(ctx)
	local := now.In(s.loc)
	startToday := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, s.loc)
	start7 := startToday.AddDate(0, 0, -6)

	out := &Summary{OrdersByStatus: map[string]int64{}, LowStock: []LowStock{}}

	var rows []struct {
		Status string
		N      int64
	}
	if err := db.Raw(`SELECT status, COUNT(*) AS n FROM orders GROUP BY status`).Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, r := range rows {
		out.OrdersByStatus[r.Status] = r.N
	}

	// Paid payments of the last 7 days, grouped by the store's calendar day
	// in Go. Grouping in SQL would need SQL Server's Windows time zone names
	// ("SE Asia Standard Time"), which are easy to get wrong.
	var paid []struct {
		PaidAt time.Time
		Amount int64
	}
	err := db.Raw(`SELECT paid_at, amount FROM payments
		WHERE status = N'SUCCESS' AND paid_at >= ?`, start7.UTC()).Scan(&paid).Error
	if err != nil {
		return nil, err
	}
	byDay := map[string]DayRevenue{}
	for _, p := range paid {
		key := p.PaidAt.In(s.loc).Format("2006-01-02")
		d := byDay[key]
		d.Date, d.Revenue, d.Orders = key, d.Revenue+p.Amount, d.Orders+1
		byDay[key] = d
	}
	for i := 0; i < 7; i++ {
		key := start7.AddDate(0, 0, i).Format("2006-01-02")
		d, ok := byDay[key]
		if !ok {
			d = DayRevenue{Date: key}
		}
		out.Last7Days = append(out.Last7Days, d)
	}
	today := out.Last7Days[6]
	out.RevenueToday, out.PaidToday = today.Revenue, today.Orders

	if err := db.Raw(`SELECT TOP 10 id, name, stock FROM products
		WHERE deleted_at IS NULL AND stock <= ? ORDER BY stock, name`, LowStockThreshold).
		Scan(&out.LowStock).Error; err != nil {
		return nil, err
	}
	if err := db.Raw(`SELECT COUNT(*) FROM users WHERE role = N'customer' AND deleted_at IS NULL`).Scan(&out.Customers).Error; err != nil {
		return nil, err
	}
	return out, nil
}

type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// Get handles GET /admin/dashboard.
func (h *Handler) Get(c *gin.Context) error {
	sum, err := h.svc.Summary(c.Request.Context(), time.Now())
	if err != nil {
		return apperror.Internal(err)
	}
	return response.OK(c, "Dashboard", sum)
}
