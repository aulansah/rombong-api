package order

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/aulansah/rombong-api/internal/modules/address"
	"github.com/aulansah/rombong-api/internal/modules/cart"
	"github.com/aulansah/rombong-api/internal/modules/product"
	"github.com/aulansah/rombong-api/internal/utils"
	"github.com/aulansah/rombong-api/pkg/apperror"
)

// Repository is what the service needs from the persistence layer.
type Repository interface {
	Create(ctx context.Context, o *Order) error
	FindByID(ctx context.Context, id uuid.UUID) (*Order, error)
	List(ctx context.Context, userID *uuid.UUID, status Status, offset, limit int) ([]Order, int64, error)
	TransitionStatus(ctx context.Context, id uuid.UUID, from, to Status) (bool, error)
	Ship(ctx context.Context, id uuid.UUID, tracking string, at time.Time) (bool, error)
	Complete(ctx context.Context, id, userID uuid.UUID, at time.Time) (bool, error)
}

// CartStore gives the order service access to the user's cart.
type CartStore interface {
	GetForCheckout(ctx context.Context, userID uuid.UUID) (*cart.Cart, error)
	Clear(ctx context.Context, cartID uuid.UUID) error
}

// StockManager changes product stock atomically.
type StockManager interface {
	DecreaseStock(ctx context.Context, id uuid.UUID, qty int) (*product.Product, error)
	IncreaseStock(ctx context.Context, id uuid.UUID, qty int) error
}

// CacheInvalidator drops cached product data after stock changed.
type CacheInvalidator interface {
	InvalidateCache(ctx context.Context, ids ...uuid.UUID)
}

// AddressQuoter looks up one of the user's addresses and prices delivery.
type AddressQuoter interface {
	Quote(ctx context.Context, userID, id uuid.UUID) (*address.Address, address.Quote, error)
}

// Transactor runs a function inside one database transaction.
type Transactor interface {
	WithinTx(ctx context.Context, fn func(ctx context.Context) error) error
}

type Service struct {
	repo      Repository
	carts     CartStore
	stock     StockManager
	cache     CacheInvalidator
	tx        Transactor
	addresses AddressQuoter
}

func NewService(repo Repository, carts CartStore, stock StockManager, cache CacheInvalidator, tx Transactor, addresses AddressQuoter) *Service {
	return &Service{repo: repo, carts: carts, stock: stock, cache: cache, tx: tx, addresses: addresses}
}

// line is one product to put in an order.
type line struct {
	productID uuid.UUID
	quantity  int
	name      string // for error messages only; the order uses the DB name
}

// Create places an order. Without req.Items it converts the user's cart and
// empties it; with req.Items ("Buy now") it orders exactly those products
// and leaves the cart alone.
//
// Everything runs in one transaction: reserving stock for every item,
// inserting the order with its item snapshots, and clearing the cart. If any
// step fails (for example one product is out of stock) the whole checkout is
// rolled back and no stock is lost.
//
// Prices and names come from the row returned by the stock update itself,
// never from the request, so the client cannot influence what it pays.
func (s *Service) Create(ctx context.Context, userID uuid.UUID, req CreateRequest) (*Order, error) {
	direct, err := directLines(req)
	if err != nil {
		return nil, err
	}
	ship, err := s.shipping(ctx, userID, req.AddressID)
	if err != nil {
		return nil, err
	}

	var created *Order
	var productIDs []uuid.UUID

	err = s.tx.WithinTx(ctx, func(ctx context.Context) error {
		lines := direct
		var cartID *uuid.UUID
		if lines == nil {
			c, err := s.carts.GetForCheckout(ctx, userID)
			if err != nil {
				return err
			}
			if len(c.Items) == 0 {
				return apperror.BadRequest("Cart is empty")
			}
			for _, it := range c.Items {
				lines = append(lines, line{productID: it.ProductID, quantity: it.Quantity, name: it.Product.Name})
			}
			cartID = &c.ID
		}

		// Always lock product rows in the same order. Two checkouts that
		// share products would otherwise be able to deadlock each other.
		sort.Slice(lines, func(i, j int) bool {
			return lines[i].productID.String() < lines[j].productID.String()
		})

		order := &Order{
			UserID: userID,
			Status: StatusPending,
			Items:  make([]Item, 0, len(lines)),
		}
		for _, it := range lines {
			p, err := s.stock.DecreaseStock(ctx, it.productID, it.quantity)
			if errors.Is(err, product.ErrInsufficientStock) {
				name := it.name
				if name == "" {
					name = "A product in your order"
				}
				return apperror.Conflict(fmt.Sprintf("%s is out of stock or no longer available in the requested quantity", name))
			}
			if err != nil {
				return err
			}

			productID := p.ID
			subtotal := p.Price * int64(it.quantity)
			order.Items = append(order.Items, Item{
				ProductID:   &productID,
				ProductName: p.Name,
				UnitPrice:   p.Price,
				Quantity:    it.quantity,
				Subtotal:    subtotal,
			})
			order.TotalAmount += subtotal
			productIDs = append(productIDs, p.ID)
		}

		number, err := newOrderNumber()
		if err != nil {
			return err
		}
		order.OrderNumber = number
		if ship != nil {
			ship.apply(order)
		}

		if err := s.repo.Create(ctx, order); err != nil {
			return err
		}
		if cartID != nil {
			if err := s.carts.Clear(ctx, *cartID); err != nil {
				return err
			}
		}
		created = order
		return nil
	})
	if err != nil {
		return nil, wrap(err)
	}

	// Only after a successful commit: cached products now show stale stock.
	s.cache.InvalidateCache(ctx, productIDs...)
	return created, nil
}

// shippingSnapshot is the delivery part of a new order.
type shippingSnapshot struct {
	addr  *address.Address
	quote address.Quote
}

func (sh *shippingSnapshot) apply(o *Order) {
	a := sh.addr
	name, phone, text := a.RecipientName, a.Phone, a.FullText()
	lat, lng, km := a.Latitude, a.Longitude, sh.quote.DistanceKm
	o.ShippingName, o.ShippingPhone, o.ShippingAddress = &name, &phone, &text
	o.ShippingLat, o.ShippingLng, o.ShippingDistanceKm = &lat, &lng, &km
	o.ShippingFee = sh.quote.Fee
	o.TotalAmount += sh.quote.Fee
}

// shipping resolves the chosen address and its fee before the transaction
// starts. Orders without an address have no delivery and no fee.
func (s *Service) shipping(ctx context.Context, userID uuid.UUID, addressID string) (*shippingSnapshot, error) {
	if addressID == "" {
		return nil, nil
	}
	id, err := uuid.Parse(addressID)
	if err != nil {
		return nil, apperror.BadRequest("Invalid address_id")
	}
	a, q, err := s.addresses.Quote(ctx, userID, id)
	if err != nil {
		return nil, err
	}
	return &shippingSnapshot{addr: a, quote: q}, nil
}

// directLines turns "Buy now" items into order lines, merging repeated
// products. It returns nil when the request has no items (cart checkout).
func directLines(req CreateRequest) ([]line, error) {
	if len(req.Items) == 0 {
		return nil, nil
	}
	index := map[uuid.UUID]int{}
	var lines []line
	for _, it := range req.Items {
		id, err := uuid.Parse(it.ProductID)
		if err != nil {
			return nil, apperror.BadRequest("Invalid product_id")
		}
		if i, ok := index[id]; ok {
			lines[i].quantity += it.Quantity
			continue
		}
		index[id] = len(lines)
		lines = append(lines, line{productID: id, quantity: it.Quantity})
	}
	return lines, nil
}

// Get returns an order the caller is allowed to see. A customer asking for
// someone else's order gets 404 rather than 403, so the API does not confirm
// that the order exists.
func (s *Service) Get(ctx context.Context, userID uuid.UUID, isAdmin bool, id uuid.UUID) (*Order, error) {
	o, err := s.repo.FindByID(ctx, id)
	if errors.Is(err, apperror.ErrNotFound) || (err == nil && !isAdmin && o.UserID != userID) {
		return nil, apperror.NotFound("Order not found")
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}
	return o, nil
}

// List returns the caller's own orders, or all orders for an admin,
// optionally only those with one status.
func (s *Service) List(ctx context.Context, userID uuid.UUID, isAdmin bool, status string, offset, limit int) ([]Order, int64, error) {
	st := Status(strings.ToUpper(strings.TrimSpace(status)))
	if st != "" && !validStatus(st) {
		return nil, 0, apperror.BadRequest("Unknown order status")
	}
	var filter *uuid.UUID
	if !isAdmin {
		filter = &userID
	}
	orders, total, err := s.repo.List(ctx, filter, st, offset, limit)
	if err != nil {
		return nil, 0, apperror.Internal(err)
	}
	return orders, total, nil
}

// Cancel cancels a PENDING order and returns its items to stock, atomically.
// Paid orders cannot be cancelled here because that would require a refund
// flow, which is out of scope.
func (s *Service) Cancel(ctx context.Context, userID uuid.UUID, isAdmin bool, id uuid.UUID) (*Order, error) {
	o, err := s.Get(ctx, userID, isAdmin, id)
	if err != nil {
		return nil, err
	}

	var productIDs []uuid.UUID
	err = s.tx.WithinTx(ctx, func(ctx context.Context) error {
		// The compare-and-swap guarantees stock is restored exactly once,
		// even if two cancel requests (or a cancel and a payment) race.
		ok, err := s.repo.TransitionStatus(ctx, o.ID, StatusPending, StatusCancelled)
		if err != nil {
			return err
		}
		if !ok {
			return apperror.Conflict("Only orders with status PENDING can be cancelled")
		}
		for _, it := range o.Items {
			if it.ProductID == nil {
				continue
			}
			if err := s.stock.IncreaseStock(ctx, *it.ProductID, it.Quantity); err != nil {
				return err
			}
			productIDs = append(productIDs, *it.ProductID)
		}
		return nil
	})
	if err != nil {
		return nil, wrap(err)
	}

	s.cache.InvalidateCache(ctx, productIDs...)
	return s.Get(ctx, userID, isAdmin, id)
}

// UpdateStatus moves an order along the fulfilment state machine (admin).
// Shipping requires a tracking number.
func (s *Service) UpdateStatus(ctx context.Context, adminID, id uuid.UUID, req UpdateStatusRequest) (*Order, error) {
	target := Status(strings.ToUpper(req.Status))
	tracking := strings.TrimSpace(req.TrackingNumber)

	o, err := s.Get(ctx, adminID, true, id)
	if err != nil {
		return nil, err
	}
	if !CanTransition(o.Status, target) {
		return nil, apperror.Conflict(fmt.Sprintf("Order status cannot change from %s to %s", o.Status, target))
	}
	if target == StatusShipped && tracking == "" {
		return nil, apperror.BadRequest("tracking_number is required when shipping an order")
	}
	if target == StatusCancelled {
		return s.Cancel(ctx, adminID, true, id)
	}

	var ok bool
	if target == StatusShipped {
		ok, err = s.repo.Ship(ctx, id, tracking, time.Now().UTC())
	} else {
		ok, err = s.repo.TransitionStatus(ctx, id, o.Status, target)
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}
	if !ok {
		return nil, apperror.Conflict("Order status was changed by another request, please reload")
	}
	return s.Get(ctx, adminID, true, id)
}

// Complete is the buyer confirming that a SHIPPED order arrived. Only the
// order's owner can do it; anyone else gets 404, like for Get.
func (s *Service) Complete(ctx context.Context, userID, id uuid.UUID) (*Order, error) {
	o, err := s.Get(ctx, userID, false, id)
	if err != nil {
		return nil, err
	}
	ok, err := s.repo.Complete(ctx, o.ID, userID, time.Now().UTC())
	if err != nil {
		return nil, apperror.Internal(err)
	}
	if !ok {
		return nil, apperror.Conflict("Only shipped orders can be confirmed as received")
	}
	return s.Get(ctx, userID, false, id)
}

func validStatus(s Status) bool {
	switch s {
	case StatusPending, StatusPaid, StatusProcessing, StatusShipped, StatusCompleted, StatusCancelled:
		return true
	}
	return false
}

// wrap keeps business errors as they are and hides everything else behind a
// generic 500.
func wrap(err error) error {
	var appErr *apperror.AppError
	if errors.As(err, &appErr) {
		return appErr
	}
	return apperror.Internal(err)
}

func newOrderNumber() (string, error) {
	suffix, err := utils.RandomHex(4)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("ORD-%s-%s", time.Now().UTC().Format("20060102"), strings.ToUpper(suffix)), nil
}
