package payment

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPaymentCode(t *testing.T) {
	for method, prefix := range vaPrefix {
		code, err := paymentCode(method, "PAY-1")
		require.NoError(t, err)
		assert.Regexp(t, "^"+prefix+`\d{11}$`, code, method)
	}

	qris, err := paymentCode(MethodQRIS, "PAY-1")
	require.NoError(t, err)
	assert.Equal(t, "ROMBONG-QRIS:PAY-1", qris)

	_, err = paymentCode("cash", "PAY-1")
	assert.Error(t, err)
}

func TestVirtualAccountsAreRandom(t *testing.T) {
	a, _ := paymentCode(MethodVABCA, "PAY-1")
	b, _ := paymentCode(MethodVABCA, "PAY-1")
	assert.NotEqual(t, a, b)
}
