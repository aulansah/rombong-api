// Package cart manages each customer's shopping cart.
package cart

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/aulansah/rombong-api/internal/database"
	"github.com/aulansah/rombong-api/internal/modules/product"
	"github.com/aulansah/rombong-api/pkg/apperror"
)

// Cart is the carts table: exactly one cart per user.
type Cart struct {
	ID        uuid.UUID `gorm:"primaryKey"`
	UserID    uuid.UUID
	Items     []Item `gorm:"foreignKey:CartID"`
	CreatedAt time.Time
	UpdatedAt time.Time
}

// BeforeCreate gives a new row its ID. IDs are generated in Go rather than
// by the database, so the code knows the ID before the INSERT runs.
func (c *Cart) BeforeCreate(*gorm.DB) error {
	if c.ID == uuid.Nil {
		c.ID = uuid.New()
	}
	return nil
}

// Item is the cart_items table. It stores no price: a cart always reflects
// the current product price, which is read through the Product relation.
type Item struct {
	ID        uuid.UUID `gorm:"primaryKey"`
	CartID    uuid.UUID
	ProductID uuid.UUID
	Product   product.Product `gorm:"foreignKey:ProductID"`
	Quantity  int
	CreatedAt time.Time
	UpdatedAt time.Time
}

// BeforeCreate gives a new row its ID. IDs are generated in Go rather than
// by the database, so the code knows the ID before the INSERT runs.
func (i *Item) BeforeCreate(*gorm.DB) error {
	if i.ID == uuid.Nil {
		i.ID = uuid.New()
	}
	return nil
}

// TableName keeps the table called cart_items (GORM would derive "items").
func (Item) TableName() string { return "cart_items" }

// AddItemRequest is the body of POST /cart/items.
type AddItemRequest struct {
	ProductID string `json:"product_id" validate:"required,uuid"`
	Quantity  int    `json:"quantity" validate:"required,gt=0,lte=1000"`
}

// UpdateItemRequest is the body of PUT /cart/items/:id.
type UpdateItemRequest struct {
	Quantity int `json:"quantity" validate:"required,gt=0,lte=1000"`
}

// ItemResponse is one line of the cart.
type ItemResponse struct {
	ID          uuid.UUID `json:"id"`
	ProductID   uuid.UUID `json:"product_id"`
	ProductName string    `json:"product_name"`
	ProductSlug string    `json:"product_slug"`
	UnitPrice   int64     `json:"unit_price"`
	Quantity    int       `json:"quantity"`
	Subtotal    int64     `json:"subtotal"`
	// Available is false when the product was removed or has less stock
	// than the requested quantity, so the client can warn before checkout.
	Available bool `json:"available"`
}

// Response is the cart with totals computed at read time.
type Response struct {
	ID          uuid.UUID      `json:"id"`
	Items       []ItemResponse `json:"items"`
	TotalItems  int            `json:"total_items"`
	TotalAmount int64          `json:"total_amount"`
}

// ToResponse computes subtotals and the cart total from current prices.
// Totals are derived on every read instead of being stored, so they can
// never drift from the items.
func ToResponse(c *Cart) Response {
	res := Response{ID: c.ID, Items: make([]ItemResponse, 0, len(c.Items))}
	for _, it := range c.Items {
		exists := it.Product.ID != uuid.Nil
		line := ItemResponse{
			ID:          it.ID,
			ProductID:   it.ProductID,
			ProductName: it.Product.Name,
			ProductSlug: it.Product.Slug,
			UnitPrice:   it.Product.Price,
			Quantity:    it.Quantity,
			Subtotal:    it.Product.Price * int64(it.Quantity),
			Available:   exists && it.Product.Stock >= it.Quantity,
		}
		res.Items = append(res.Items, line)
		res.TotalItems += it.Quantity
		res.TotalAmount += line.Subtotal
	}
	return res
}

// ---------------------------------------------------------------------------
// Repository
// ---------------------------------------------------------------------------

type GormRepository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *GormRepository { return &GormRepository{db: db} }

// GetOrCreate returns the user's cart with its items, creating an empty cart
// on first use.
func (r *GormRepository) GetOrCreate(ctx context.Context, userID uuid.UUID) (*Cart, error) {
	return r.load(ctx, userID, false)
}

// GetForCheckout is GetOrCreate plus an update lock on the cart row
// (WITH (UPDLOCK, ROWLOCK) in SQL Server). It must be called inside a transaction. The lock serializes
// concurrent checkouts of the same user: the second one waits, then finds the
// cart already emptied, so one cart can never become two orders.
func (r *GormRepository) GetForCheckout(ctx context.Context, userID uuid.UUID) (*Cart, error) {
	return r.load(ctx, userID, true)
}

func (r *GormRepository) load(ctx context.Context, userID uuid.UUID, lock bool) (*Cart, error) {
	db := database.FromContext(ctx, r.db)

	if err := r.ensureCart(db, userID); err != nil {
		return nil, err
	}
	if lock {
		// The update lock is held until the transaction ends. A second
		// checkout of the same user waits here.
		var id string
		if err := db.Raw("SELECT id FROM carts WITH (UPDLOCK, ROWLOCK) WHERE user_id = ?", userID).
			Scan(&id).Error; err != nil {
			return nil, err
		}
	}

	var c Cart
	err := db.
		Preload("Items", func(tx *gorm.DB) *gorm.DB { return tx.Order("cart_items.created_at ASC") }).
		Preload("Items.Product").
		First(&c, "user_id = ?", userID).Error
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// ensureCart creates the user's cart if it does not exist yet. When two
// requests create it at the same moment, the unique index on user_id lets
// only one INSERT through; the other one's duplicate-key error is ignored.
func (r *GormRepository) ensureCart(db *gorm.DB, userID uuid.UUID) error {
	var n int64
	if err := db.Model(&Cart{}).Where("user_id = ?", userID).Count(&n).Error; err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	err := db.Create(&Cart{UserID: userID}).Error
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return nil
	}
	return err
}

func (r *GormRepository) FindItem(ctx context.Context, cartID, itemID uuid.UUID) (*Item, error) {
	var it Item
	err := database.FromContext(ctx, r.db).First(&it, "id = ? AND cart_id = ?", itemID, cartID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, apperror.ErrNotFound
	}
	return &it, err
}

// UpsertItem sets the quantity of a product in the cart, inserting the row
// if the product is not in the cart yet.
func (r *GormRepository) UpsertItem(ctx context.Context, cartID, productID uuid.UUID, quantity int) error {
	db := database.FromContext(ctx, r.db)
	update := func() *gorm.DB {
		return db.Model(&Item{}).Where("cart_id = ? AND product_id = ?", cartID, productID).
			Updates(map[string]any{"quantity": quantity, "updated_at": time.Now().UTC()})
	}

	res := update()
	if res.Error != nil || res.RowsAffected > 0 {
		return res.Error
	}
	err := db.Create(&Item{CartID: cartID, ProductID: productID, Quantity: quantity}).Error
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		// Another request inserted the same product first: update that row.
		return update().Error
	}
	return err
}

func (r *GormRepository) UpdateItemQuantity(ctx context.Context, itemID uuid.UUID, quantity int) error {
	return database.FromContext(ctx, r.db).Model(&Item{}).
		Where("id = ?", itemID).Update("quantity", quantity).Error
}

func (r *GormRepository) DeleteItem(ctx context.Context, itemID uuid.UUID) error {
	return database.FromContext(ctx, r.db).Delete(&Item{}, "id = ?", itemID).Error
}

// Clear removes every item from the cart.
func (r *GormRepository) Clear(ctx context.Context, cartID uuid.UUID) error {
	return database.FromContext(ctx, r.db).Delete(&Item{}, "cart_id = ?", cartID).Error
}
