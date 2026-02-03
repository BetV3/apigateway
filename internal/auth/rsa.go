package auth

import (
	"crypto/rsa"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"math/big"
)

func parseRSAPublicKey(nStr, eStr string) (*rsa.PublicKey, error) {
	// Decode the modulus (n)
	nBytes, err := base64.RawURLEncoding.DecodeString(nStr)
	if err != nil {
		return nil, errors.New("failed to decode modulus")
	}
	n := new(big.Int).SetBytes(nBytes)

	// Decode the exponent (e)
	eBytes, err := base64.RawURLEncoding.DecodeString(eStr)
	if err != nil {
		return nil, errors.New("failed to decode exponent")
	}

	// Pad to 8 bytes for uint64
	for len(eBytes) < 8 {
		eBytes = append([]byte{0}, eBytes...)
	}
	e := binary.BigEndian.Uint64(eBytes)

	return &rsa.PublicKey{
		N: n,
		E: int(e),
	}, nil
}
