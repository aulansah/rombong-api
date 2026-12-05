package payment

import (
	"crypto/rand"
	"fmt"
	"math/big"
)

// Payment methods offered in simulated mode. With Midtrans the buyer picks
// the method on the Midtrans page instead.
const (
	MethodVABCA     = "va_bca"
	MethodVABRI     = "va_bri"
	MethodVAMandiri = "va_mandiri"
	MethodQRIS      = "qris"
	MethodGoPay     = "gopay"
)

// vaPrefix is the company prefix in front of a virtual account number, as
// each bank issues them (values are illustrative).
var vaPrefix = map[string]string{
	MethodVABCA:     "39358",
	MethodVABRI:     "26215",
	MethodVAMandiri: "89508",
}

// paymentCode returns what the buyer needs to pay with the method: a
// virtual account number for transfers, or the payload of a QRIS / GoPay
// QR code.
func paymentCode(method, reference string) (string, error) {
	if prefix, ok := vaPrefix[method]; ok {
		digits, err := randomDigits(11)
		if err != nil {
			return "", err
		}
		return prefix + digits, nil
	}
	switch method {
	case MethodQRIS:
		return "ROMBONG-QRIS:" + reference, nil
	case MethodGoPay:
		return "ROMBONG-GOPAY:" + reference, nil
	}
	return "", fmt.Errorf("unknown payment method %q", method)
}

func randomDigits(n int) (string, error) {
	out := make([]byte, n)
	for i := range out {
		d, err := rand.Int(rand.Reader, big.NewInt(10))
		if err != nil {
			return "", err
		}
		out[i] = byte('0' + d.Int64())
	}
	return string(out), nil
}
