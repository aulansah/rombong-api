package address

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
)

var depok = Shipping{StoreLat: -6.4025, StoreLng: 106.7942, BaseFee: 8000, PerKm: 2500, MaxDistanceKm: 40}

func TestHaversineKnownDistance(t *testing.T) {
	// Depok to Monas (Jakarta) is roughly 26 km in a straight line.
	km := haversineKm(-6.4025, 106.7942, -6.1754, 106.8272)
	assert.InDelta(t, 25.5, km, 1.5)
	assert.InDelta(t, 0, haversineKm(-6.4, 106.8, -6.4, 106.8), 1e-9)
}

func TestQuote(t *testing.T) {
	q, err := depok.Quote(-6.4025, 106.7942)
	assert.NoError(t, err)
	assert.Equal(t, Quote{DistanceKm: 0, Fee: 8000}, q, "same place: base fee only")

	q, err = depok.Quote(-6.1754, 106.8272) // Monas
	assert.NoError(t, err)
	assert.Equal(t, int64(8000+2500*26), q.Fee, "every started km is charged")

	_, err = depok.Quote(-6.9175, 107.6191) // Bandung, ~120 km
	assert.True(t, errors.Is(err, ErrTooFar))

	unlimited := depok
	unlimited.MaxDistanceKm = 0
	_, err = unlimited.Quote(-6.9175, 107.6191)
	assert.NoError(t, err)
}

func TestFullText(t *testing.T) {
	a := Address{AddressLine: "Jl. Margonda Raya No. 1", City: "Depok", PostalCode: "16424", Notes: "pagar hijau"}
	assert.Equal(t, "Jl. Margonda Raya No. 1, Depok, 16424 (pagar hijau)", a.FullText())
	a.PostalCode, a.Notes = "", ""
	assert.Equal(t, "Jl. Margonda Raya No. 1, Depok", a.FullText())
}
