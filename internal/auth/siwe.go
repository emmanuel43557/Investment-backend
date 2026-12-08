package auth

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

// GenerateNonce returns a 32-byte hex nonce.
func GenerateNonce() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate nonce: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// SIWEMessage is the Sign-In With Ethereum message the client must sign.
type SIWEMessage struct {
	Domain   string
	Address  string
	URI      string
	ChainID  int
	Nonce    string
	IssuedAt time.Time
}

// Build returns the EIP-4361 plaintext the wallet signs.
func (m SIWEMessage) Build() string {
	return fmt.Sprintf(
		"%s wants you to sign in with your Ethereum account:\n%s\n\nSign in to %s.\n\nURI: %s\nVersion: 1\nChain ID: %d\nNonce: %s\nIssued At: %s",
		m.Domain,
		m.Address,
		m.Domain,
		m.URI,
		m.ChainID,
		m.Nonce,
		m.IssuedAt.UTC().Format(time.RFC3339),
	)
}

// VerifySignature recovers the signer from a personal_sign signature and
// returns true if it matches the expected address (case-insensitive).
func VerifySignature(message, hexSig, expectedAddress string) (bool, error) {
	sigBytes, err := hex.DecodeString(strings.TrimPrefix(hexSig, "0x"))
	if err != nil {
		return false, fmt.Errorf("decode signature: %w", err)
	}
	if len(sigBytes) != 65 {
		return false, fmt.Errorf("invalid signature length %d", len(sigBytes))
	}
	if !common.IsHexAddress(expectedAddress) {
		return false, fmt.Errorf("invalid expected address")
	}

	// Ethereum personal_sign prefixes the message.
	prefixed := fmt.Sprintf("\x19Ethereum Signed Message:\n%d%s", len(message), message)
	hash := crypto.Keccak256Hash([]byte(prefixed))

	// Adjust recovery id.
	if sigBytes[64] >= 27 {
		sigBytes[64] -= 27
	}
	if sigBytes[64] > 1 {
		return false, fmt.Errorf("invalid signature recovery id")
	}

	pubKey, err := crypto.SigToPub(hash.Bytes(), sigBytes)
	if err != nil {
		return false, fmt.Errorf("recover public key: %w", err)
	}

	recovered := crypto.PubkeyToAddress(*pubKey)
	expected := common.HexToAddress(expectedAddress)
	return recovered == expected, nil
}

// NormalizeAddress returns the lowercase hex address with 0x prefix.
func NormalizeAddress(address string) string {
	if !common.IsHexAddress(address) {
		return ""
	}
	return strings.ToLower(common.HexToAddress(address).Hex())
}
