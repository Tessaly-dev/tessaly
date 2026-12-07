// SPDX-License-Identifier: Apache-2.0

package push

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
)

// recordSize is the rs field of the aes128gcm header. One record holds the
// whole message, so it only has to be larger than the message.
const recordSize = 4096

// MaxPayload is the largest message a browser is sure to accept.
const MaxPayload = 3000

// b64 is the base64 form Web Push uses for keys: URL-safe, no padding.
var b64 = base64.RawURLEncoding

// decodeKey reads a base64url key, with or without padding.
func decodeKey(s string) ([]byte, error) {
	for len(s)%4 != 0 && len(s) > 0 && s[len(s)-1] == '=' {
		s = s[:len(s)-1]
	}
	return b64.DecodeString(s)
}

// encrypt seals plaintext for one browser as RFC 8291 describes, with the
// aes128gcm content coding of RFC 8188. p256dh and auth are the browser's
// public key and auth secret. salt and server are random for each message;
// tests pass fixed ones.
func encrypt(plaintext []byte, p256dh, auth []byte, salt []byte, server *ecdh.PrivateKey) ([]byte, error) {
	if len(plaintext) > MaxPayload {
		return nil, errors.New("push message is too long")
	}
	if len(auth) != 16 {
		return nil, errors.New("the browser's auth secret must be 16 bytes")
	}
	ua, err := ecdh.P256().NewPublicKey(p256dh)
	if err != nil {
		return nil, errors.New("the browser's public key is not a P-256 key")
	}
	if salt == nil {
		salt = make([]byte, 16)
		_, _ = rand.Read(salt)
	}
	if server == nil {
		if server, err = ecdh.P256().GenerateKey(rand.Reader); err != nil {
			return nil, err
		}
	}
	shared, err := server.ECDH(ua)
	if err != nil {
		return nil, err
	}
	asPublic := server.PublicKey().Bytes()

	// key_info = "WebPush: info" || 0x00 || ua_public || as_public
	keyInfo := append(append([]byte("WebPush: info\x00"), p256dh...), asPublic...)
	ikm, err := hkdf.Key(sha256.New, shared, auth, string(keyInfo), 32)
	if err != nil {
		return nil, err
	}
	cek, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	// Header: salt (16) || rs (4) || idlen (1) || keyid (the server's
	// public key). Then the one record, padded with the 0x02 delimiter that
	// marks the last record.
	out := make([]byte, 0, 16+4+1+len(asPublic)+len(plaintext)+1+gcm.Overhead())
	out = append(out, salt...)
	out = binary.BigEndian.AppendUint32(out, recordSize)
	out = append(out, 65) // idlen: an uncompressed P-256 point is 65 bytes
	out = append(out, asPublic...)
	record := append(append([]byte{}, plaintext...), 0x02)
	return gcm.Seal(out, nonce, record, nil), nil
}
