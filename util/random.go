package util

import (
	crand "crypto/rand"
	"encoding/hex"
)

// RandomHexString returns the hex-encoding
// of nBytes cryptographically securely generated
// random bytes.
//
// Returned string is always 2*nBytes in length.
func RandomHexString(nBytes int) string {
	b := make([]byte, nBytes)
	crand.Read(b)
	return hex.EncodeToString(b)
}
