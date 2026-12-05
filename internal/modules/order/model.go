// Package order turns a shopping cart into an order and manages its
// lifecycle.
package order

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Status is the lifecycle state of an order.
type Status string

const (
	StatusPending    Status = "PENDING"
	StatusPaid       Status = "PAID"
	StatusProcessing Status = "PROCESSING"
	StatusShipped    Status = "SHIPPED"
	StatusCompleted  Status = "COMPLETED"
	StatusCancelled  Status = "CANCELLED"
)

// adminTransitions is the state machine available to the seller (admin)
// through PATCH /orders/:id/status.
//
// PENDING -> PAID is deliberately absent: an order becomes PAID only through
// a successful payment. SHIPPED -> COMPLETED is absent too: the buyer
// confirms receipt with POST /orders/:id/complete, as on a marketplace.
// COMPLETED and CANCELLED are terminal.
var adminTransitions = map[Status][]Status{
	StatusPending:    {StatusCancelled},
	StatusPaid:       {StatusProcessing},
	StatusProcessing: {StatusShipped},
}

// CanTransition reports whether an admin may move an order from one status
// to another.
func CanTransition(from, to Status) bool {
	for _, allowed := range adminTransitions[from] {
		if allowed == to {
			return true
		}
	}
	return false
}

// Order is the orders table. Orders are never deleted.
type Order struct {
	ID          uuid.UUID `gorm:"primaryKey"`
	UserID      uuid.UUID
	OrderNumber string
	Status      Status
	TotalAmount int64
	Items       []Item `gorm:"foreignKey:OrderID"`
	// Snapshot of the delivery address and the shipping fee. TotalAmount
	// includes ShippingFee. All nil/zero for orders without delivery.
	ShippingName       *string
	ShippingPhone      *string
	ShippingAddress    *string
	ShippingLat        *float64
	ShippingLng        *float64
	ShippingDistanceKm *float64
	ShippingFee        int64
	// Set when the seller ships the order.
	TrackingNumber *string
	ShippedAt      *time.Time
	// Set when the buyer confirms receipt.
	CompletedAt *time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// BeforeCreate gives a new row its ID. IDs are generated in Go rather than
// by the database, so the code knows the ID before the INSERT runs.
func (o *Order) BeforeCreate(*gorm.DB) error {
	if o.ID == uuid.Nil {
		o.ID = uuid.New()
	}
	return nil
}

// Item is the order_items table. ProductName and UnitPrice are a snapshot
// taken at checkout: later changes to the product (or its deletion) must not
// rewrite history.
type Item struct {
	ID          uuid.UUID `gorm:"primaryKey"`
	OrderID     uuid.UUID
	ProductID   *uuid.UUID
	ProductName string
	UnitPrice   int64
	Quantity    int
	Subtotal    int64
}

// BeforeCreate gives a new row its ID. IDs are generated in Go rather than
// by the database, so the code knows the ID before the INSERT runs.
func (i *Item) BeforeCreate(*gorm.DB) error {
	if i.ID == uuid.Nil {
		i.ID = uuid.New()
	}
	return nil
}

// TableName keeps the table called order_items (GORM would derive "items").
func (Item) TableName() string { return "order_items" }

// UpdateStatusRequest is the body of PATCH /orders/:id/status.
// TrackingNumber is required when the status is SHIPPED.
type UpdateStatusRequest struct {
	Status         string `json:"status" validate:"required,oneof=PROCESSING SHIPPED CANCELLED"`
	TrackingNumber string `json:"tracking_number" validate:"omitempty,min=4,max=50"`
}

// CreateRequest is the optional body of POST /orders. Without items the
// order is built from the user's cart. With items ("Buy now") the order is
// built from them and the cart is left untouched. Prices always come from
// the database.
type CreateRequest struct {
	Items []CreateItem `json:"items" validate:"omitempty,min=1,max=20,dive"`
	// AddressID is one of the user's saved addresses. It is copied into the
	// order and decides the shipping fee.
	AddressID string `json:"address_id" validate:"omitempty,uuid"`
}

// CreateItem is one product of a "Buy now" order.
type CreateItem struct {
	ProductID string `json:"product_id" validate:"required,uuid"`
	Quantity  int    `json:"quantity" validate:"required,min=1,max=99"`
}

// ItemResponse is one line of an order.
type ItemResponse struct {
	ID          uuid.UUID  `json:"id"`
	ProductID   *uuid.UUID `json:"product_id"`
	ProductName string     `json:"product_name"`
	UnitPrice   int64      `json:"unit_price"`
	Quantity    int        `json:"quantity"`
	Subtotal    int64      `json:"subtotal"`
}

// Response is the public representation of an order.
type Response struct {
	ID          uuid.UUID      `json:"id"`
	UserID      uuid.UUID      `json:"user_id"`
	OrderNumber string         `json:"order_number"`
	Status      Status         `json:"status"`
	TotalAmount int64          `json:"total_amount"`
	Items       []ItemResponse `json:"items"`
	// Subtotal is the items only; TotalAmount = Subtotal + ShippingFee.
	Subtotal    int64             `json:"subtotal"`
	ShippingFee int64             `json:"shipping_fee"`
	Shipping    *ShippingResponse `json:"shipping"`
	// Shipping and receipt; null until they happen.
	TrackingNumber *string    `json:"tracking_number"`
	ShippedAt      *time.Time `json:"shipped_at"`
	CompletedAt    *time.Time `json:"completed_at"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

func ToResponse(o *Order) Response {
	res := Response{
		ID:             o.ID,
		UserID:         o.UserID,
		OrderNumber:    o.OrderNumber,
		Status:         o.Status,
		TotalAmount:    o.TotalAmount,
		Items:          make([]ItemResponse, 0, len(o.Items)),
		Subtotal:       o.TotalAmount - o.ShippingFee,
		ShippingFee:    o.ShippingFee,
		TrackingNumber: o.TrackingNumber,
		ShippedAt:      o.ShippedAt,
		CompletedAt:    o.CompletedAt,
		CreatedAt:      o.CreatedAt,
		UpdatedAt:      o.UpdatedAt,
	}
	if o.ShippingAddress != nil {
		res.Shipping = &ShippingResponse{
			RecipientName: deref(o.ShippingName),
			Phone:         deref(o.ShippingPhone),
			Address:       *o.ShippingAddress,
			Latitude:      o.ShippingLat,
			Longitude:     o.ShippingLng,
			DistanceKm:    o.ShippingDistanceKm,
		}
	}
	for _, it := range o.Items {
		res.Items = append(res.Items, ItemResponse{
			ID:          it.ID,
			ProductID:   it.ProductID,
			ProductName: it.ProductName,
			UnitPrice:   it.UnitPrice,
			Quantity:    it.Quantity,
			Subtotal:    it.Subtotal,
		})
	}
	return res
}

// ShippingResponse is the delivery address stored on an order.
type ShippingResponse struct {
	RecipientName string   `json:"recipient_name"`
	Phone         string   `json:"phone"`
	Address       string   `json:"address"`
	Latitude      *float64 `json:"latitude"`
	Longitude     *float64 `json:"longitude"`
	DistanceKm    *float64 `json:"distance_km"`
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func ToResponses(orders []Order) []Response {
	out := make([]Response, 0, len(orders))
	for i := range orders {
		out = append(out, ToResponse(&orders[i]))
	}
	return out
}
