// Package address manages a user's saved delivery addresses and prices
// shipping by distance from the store.
package address

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/aulansah/rombong-api/internal/database"
	"github.com/aulansah/rombong-api/pkg/apperror"
)

// MaxPerUser keeps the address book small.
const MaxPerUser = 10

// Address is the addresses table.
type Address struct {
	ID            uuid.UUID `gorm:"primaryKey"`
	UserID        uuid.UUID
	Label         string
	RecipientName string
	Phone         string
	AddressLine   string
	City          string
	PostalCode    string
	Notes         string
	Latitude      float64
	Longitude     float64
	IsDefault     bool
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// BeforeCreate gives a new row its ID. IDs are generated in Go rather than
// by the database, so the code knows the ID before the INSERT runs.
func (a *Address) BeforeCreate(*gorm.DB) error {
	if a.ID == uuid.Nil {
		a.ID = uuid.New()
	}
	return nil
}

// FullText is the address as one line, as printed on a shipping label.
func (a *Address) FullText() string {
	parts := []string{a.AddressLine, a.City}
	if a.PostalCode != "" {
		parts = append(parts, a.PostalCode)
	}
	text := strings.Join(parts, ", ")
	if a.Notes != "" {
		text += " (" + a.Notes + ")"
	}
	return text
}

// Request is the body of POST /addresses and PUT /addresses/:id.
type Request struct {
	Label         string  `json:"label" validate:"required,min=2,max=30"`
	RecipientName string  `json:"recipient_name" validate:"required,min=2,max=100"`
	Phone         string  `json:"phone" validate:"required,min=8,max=20,numeric"`
	AddressLine   string  `json:"address_line" validate:"required,min=5,max=300"`
	City          string  `json:"city" validate:"required,min=2,max=100"`
	PostalCode    string  `json:"postal_code" validate:"omitempty,numeric,len=5"`
	Notes         string  `json:"notes" validate:"max=200"`
	Latitude      float64 `json:"latitude" validate:"min=-90,max=90"`
	Longitude     float64 `json:"longitude" validate:"min=-180,max=180"`
	IsDefault     bool    `json:"is_default"`
}

// Response is the public representation of an address.
type Response struct {
	ID            uuid.UUID `json:"id"`
	Label         string    `json:"label"`
	RecipientName string    `json:"recipient_name"`
	Phone         string    `json:"phone"`
	AddressLine   string    `json:"address_line"`
	City          string    `json:"city"`
	PostalCode    string    `json:"postal_code"`
	Notes         string    `json:"notes"`
	Latitude      float64   `json:"latitude"`
	Longitude     float64   `json:"longitude"`
	IsDefault     bool      `json:"is_default"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

func ToResponse(a *Address) Response {
	return Response{
		ID: a.ID, Label: a.Label, RecipientName: a.RecipientName, Phone: a.Phone,
		AddressLine: a.AddressLine, City: a.City, PostalCode: a.PostalCode, Notes: a.Notes,
		Latitude: a.Latitude, Longitude: a.Longitude, IsDefault: a.IsDefault,
		CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt,
	}
}

// ---------------------------------------------------------------------------
// Shipping
// ---------------------------------------------------------------------------

// Shipping prices delivery from the store: a base fee plus a fee per started
// kilometre, as local couriers do. Orders farther than MaxDistanceKm are
// refused.
type Shipping struct {
	StoreLat, StoreLng float64
	BaseFee            int64
	PerKm              int64
	MaxDistanceKm      float64
}

// Quote is the price of delivering to one address.
type Quote struct {
	DistanceKm float64 `json:"distance_km"`
	Fee        int64   `json:"fee"`
}

// ErrTooFar means the address is outside the delivery area.
var ErrTooFar = errors.New("address is outside the delivery area")

// Quote returns the fee for delivering to (lat, lng).
func (s Shipping) Quote(lat, lng float64) (Quote, error) {
	km := math.Round(haversineKm(s.StoreLat, s.StoreLng, lat, lng)*100) / 100
	if s.MaxDistanceKm > 0 && km > s.MaxDistanceKm {
		return Quote{DistanceKm: km}, ErrTooFar
	}
	return Quote{DistanceKm: km, Fee: s.BaseFee + s.PerKm*int64(math.Ceil(km))}, nil
}

// haversineKm is the great-circle distance between two points.
func haversineKm(lat1, lng1, lat2, lng2 float64) float64 {
	const earthRadiusKm = 6371.0
	toRad := func(d float64) float64 { return d * math.Pi / 180 }
	dLat, dLng := toRad(lat2-lat1), toRad(lng2-lng1)
	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(toRad(lat1))*math.Cos(toRad(lat2))*math.Sin(dLng/2)*math.Sin(dLng/2)
	return 2 * earthRadiusKm * math.Asin(math.Sqrt(a))
}

// ---------------------------------------------------------------------------
// Repository
// ---------------------------------------------------------------------------

type GormRepository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *GormRepository { return &GormRepository{db: db} }

func (r *GormRepository) List(ctx context.Context, userID uuid.UUID) ([]Address, error) {
	var out []Address
	err := database.FromContext(ctx, r.db).Where("user_id = ?", userID).
		Order("is_default DESC, created_at ASC").Find(&out).Error
	return out, err
}

func (r *GormRepository) Count(ctx context.Context, userID uuid.UUID) (int64, error) {
	var n int64
	err := database.FromContext(ctx, r.db).Model(&Address{}).Where("user_id = ?", userID).Count(&n).Error
	return n, err
}

// Find returns the user's address; another user's address is not found.
func (r *GormRepository) Find(ctx context.Context, userID, id uuid.UUID) (*Address, error) {
	var a Address
	err := database.FromContext(ctx, r.db).First(&a, "id = ? AND user_id = ?", id, userID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, apperror.ErrNotFound
	}
	return &a, err
}

func (r *GormRepository) Save(ctx context.Context, a *Address) error {
	return database.FromContext(ctx, r.db).Save(a).Error
}

func (r *GormRepository) Delete(ctx context.Context, a *Address) error {
	return database.FromContext(ctx, r.db).Delete(a).Error
}

// ClearDefault unsets the user's default address, so another one can take
// its place without breaking the one-default unique index.
func (r *GormRepository) ClearDefault(ctx context.Context, userID uuid.UUID) error {
	return database.FromContext(ctx, r.db).Model(&Address{}).
		Where("user_id = ? AND is_default = 1", userID).Update("is_default", false).Error
}

// ---------------------------------------------------------------------------
// Service
// ---------------------------------------------------------------------------

// Repository is what the service needs from the persistence layer.
type Repository interface {
	List(ctx context.Context, userID uuid.UUID) ([]Address, error)
	Count(ctx context.Context, userID uuid.UUID) (int64, error)
	Find(ctx context.Context, userID, id uuid.UUID) (*Address, error)
	Save(ctx context.Context, a *Address) error
	Delete(ctx context.Context, a *Address) error
	ClearDefault(ctx context.Context, userID uuid.UUID) error
}

// Transactor runs a function inside one database transaction.
type Transactor interface {
	WithinTx(ctx context.Context, fn func(ctx context.Context) error) error
}

type Service struct {
	repo     Repository
	tx       Transactor
	shipping Shipping
}

func NewService(repo Repository, tx Transactor, shipping Shipping) *Service {
	return &Service{repo: repo, tx: tx, shipping: shipping}
}

func (s *Service) List(ctx context.Context, userID uuid.UUID) ([]Address, error) {
	out, err := s.repo.List(ctx, userID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	return out, nil
}

// Get returns one of the user's addresses (404 for anyone else's).
func (s *Service) Get(ctx context.Context, userID, id uuid.UUID) (*Address, error) {
	a, err := s.repo.Find(ctx, userID, id)
	if errors.Is(err, apperror.ErrNotFound) {
		return nil, apperror.NotFound("Address not found")
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}
	return a, nil
}

// Create saves a new address. The first address is always the default.
func (s *Service) Create(ctx context.Context, userID uuid.UUID, req Request) (*Address, error) {
	if err := validPoint(req); err != nil {
		return nil, err
	}
	a := &Address{UserID: userID}
	err := s.tx.WithinTx(ctx, func(ctx context.Context) error {
		n, err := s.repo.Count(ctx, userID)
		if err != nil {
			return err
		}
		if n >= MaxPerUser {
			return apperror.Conflict(fmt.Sprintf("You can save at most %d addresses", MaxPerUser))
		}
		fill(a, req)
		a.IsDefault = req.IsDefault || n == 0
		return s.save(ctx, a)
	})
	if err != nil {
		return nil, wrap(err)
	}
	return a, nil
}

// Update edits an address. Unsetting the only default is ignored: a user
// with addresses always has a default one.
func (s *Service) Update(ctx context.Context, userID, id uuid.UUID, req Request) (*Address, error) {
	if err := validPoint(req); err != nil {
		return nil, err
	}
	var a *Address
	err := s.tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		if a, err = s.Get(ctx, userID, id); err != nil {
			return err
		}
		wasDefault := a.IsDefault
		fill(a, req)
		a.IsDefault = req.IsDefault || wasDefault
		return s.save(ctx, a)
	})
	if err != nil {
		return nil, wrap(err)
	}
	return a, nil
}

// SetDefault makes an address the default one.
func (s *Service) SetDefault(ctx context.Context, userID, id uuid.UUID) (*Address, error) {
	var a *Address
	err := s.tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		if a, err = s.Get(ctx, userID, id); err != nil {
			return err
		}
		a.IsDefault = true
		return s.save(ctx, a)
	})
	if err != nil {
		return nil, wrap(err)
	}
	return a, nil
}

// Delete removes an address. If it was the default, the oldest remaining
// address becomes the default.
func (s *Service) Delete(ctx context.Context, userID, id uuid.UUID) error {
	err := s.tx.WithinTx(ctx, func(ctx context.Context) error {
		a, err := s.Get(ctx, userID, id)
		if err != nil {
			return err
		}
		if err := s.repo.Delete(ctx, a); err != nil {
			return err
		}
		if !a.IsDefault {
			return nil
		}
		rest, err := s.repo.List(ctx, userID)
		if err != nil || len(rest) == 0 {
			return err
		}
		rest[0].IsDefault = true
		return s.repo.Save(ctx, &rest[0])
	})
	return wrap(err)
}

// Quote prices delivery to one of the user's addresses.
func (s *Service) Quote(ctx context.Context, userID, id uuid.UUID) (*Address, Quote, error) {
	a, err := s.Get(ctx, userID, id)
	if err != nil {
		return nil, Quote{}, err
	}
	q, err := s.shipping.Quote(a.Latitude, a.Longitude)
	if errors.Is(err, ErrTooFar) {
		return a, q, apperror.Conflict(fmt.Sprintf("This address is %.1f km away; we deliver up to %.0f km", q.DistanceKm, s.shipping.MaxDistanceKm))
	}
	return a, q, nil
}

// save clears the previous default first when this address becomes the
// default, keeping the unique index satisfied inside the transaction.
func (s *Service) save(ctx context.Context, a *Address) error {
	if a.IsDefault {
		if err := s.repo.ClearDefault(ctx, a.UserID); err != nil {
			return err
		}
	}
	return s.repo.Save(ctx, a)
}

func fill(a *Address, req Request) {
	a.Label = strings.TrimSpace(req.Label)
	a.RecipientName = strings.TrimSpace(req.RecipientName)
	a.Phone = strings.TrimSpace(req.Phone)
	a.AddressLine = strings.TrimSpace(req.AddressLine)
	a.City = strings.TrimSpace(req.City)
	a.PostalCode = strings.TrimSpace(req.PostalCode)
	a.Notes = strings.TrimSpace(req.Notes)
	a.Latitude = req.Latitude
	a.Longitude = req.Longitude
}

// validPoint rejects the 0,0 point, which is what an app sends when the
// buyer never picked a location on the map.
func validPoint(req Request) error {
	if req.Latitude == 0 && req.Longitude == 0 {
		return apperror.BadRequest("Pick the location on the map")
	}
	return nil
}

func wrap(err error) error {
	if err == nil {
		return nil
	}
	var appErr *apperror.AppError
	if errors.As(err, &appErr) {
		return appErr
	}
	return apperror.Internal(err)
}
