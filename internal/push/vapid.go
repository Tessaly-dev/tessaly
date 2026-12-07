// SPDX-License-Identifier: Apache-2.0

package push

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/url"
	"time"
)

// Keys is the VAPID key pair (RFC 8292) that proves to a push service that
// messages come from the server the browser subscribed to. Tessaly makes it
// once, on this machine, and keeps it in its database.
type Keys struct {
	priv *ecdsa.PrivateKey
}

// NewKeys makes a fresh key pair.
func NewKeys() (Keys, error) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return Keys{}, err
	}
	return Keys{priv: priv}, nil
}

// ParseKeys reads a key pair saved with Keys.String.
func ParseKeys(s string) (Keys, error) {
	raw, err := decodeKey(s)
	if err != nil {
		return Keys{}, fmt.Errorf("push key: %w", err)
	}
	priv, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), raw)
	if err != nil {
		return Keys{}, fmt.Errorf("push key: %w", err)
	}
	return Keys{priv: priv}, nil
}

// String returns the private key for saving. Keep it secret.
func (k Keys) String() string {
	raw, _ := k.priv.Bytes()
	return b64.EncodeToString(raw)
}

// Public returns the public key as the browser wants it in
// applicationServerKey: base64url of the uncompressed point.
func (k Keys) Public() string {
	raw, _ := k.priv.PublicKey.Bytes()
	return b64.EncodeToString(raw)
}

// authorization returns the Authorization header for a message to
// endpoint: a JWT signed with the private key, valid for 12 hours, whose
// audience is the push service's origin.
func (k Keys) authorization(endpoint, subject string, now time.Time) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", err
	}
	header := b64.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`))
	claims, err := json.Marshal(map[string]any{
		"aud": u.Scheme + "://" + u.Host,
		"exp": now.Add(12 * time.Hour).Unix(),
		"sub": subject,
	})
	if err != nil {
		return "", err
	}
	signed := header + "." + b64.EncodeToString(claims)
	sum := sha256.Sum256([]byte(signed))
	r, s, err := ecdsa.Sign(rand.Reader, k.priv, sum[:])
	if err != nil {
		return "", err
	}
	// ES256 signatures are r || s, each 32 bytes.
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return "vapid t=" + signed + "." + b64.EncodeToString(sig) + ", k=" + k.Public(), nil
}
