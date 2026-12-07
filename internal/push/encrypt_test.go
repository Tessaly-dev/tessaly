// SPDX-License-Identifier: Apache-2.0

package push

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/binary"
	"testing"
)

func mustKey(t *testing.T, s string) []byte {
	t.Helper()
	b, err := decodeKey(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestEncryptRFC8291 checks the example in RFC 8291, appendix A.
func TestEncryptRFC8291(t *testing.T) {
	asPriv, err := ecdh.P256().NewPrivateKey(mustKey(t, "yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"))
	if err != nil {
		t.Fatal(err)
	}
	uaPublic := mustKey(t, "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4")
	auth := mustKey(t, "BTBZMqHH6r4Tts7J_aSIgg")
	salt := mustKey(t, "DGv6ra1nlYgDCS1FRnbzlw")

	got, err := encrypt([]byte("When I grow up, I want to be a watermelon"), uaPublic, auth, salt, asPriv)
	if err != nil {
		t.Fatal(err)
	}
	want := "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
	if b64.EncodeToString(got) != want {
		t.Fatalf("encrypt = %s\nwant      %s", b64.EncodeToString(got), want)
	}
}

// TestEncryptRoundTrip decrypts as a browser would, with random keys.
func TestEncryptRoundTrip(t *testing.T) {
	ua, err := ecdh.P256().GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	auth := bytes.Repeat([]byte{7}, 16)
	msg := []byte(`{"title":"fix-login","body":"Ready to review"}`)
	sealed, err := encrypt(msg, ua.PublicKey().Bytes(), auth, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := decrypt(t, sealed, ua, auth); !bytes.Equal(got, msg) {
		t.Fatalf("decrypt = %q, want %q", got, msg)
	}
}

func TestEncryptRejects(t *testing.T) {
	ua, _ := ecdh.P256().GenerateKey(nil)
	good := ua.PublicKey().Bytes()
	auth := make([]byte, 16)
	if _, err := encrypt([]byte("x"), good, auth[:8], nil, nil); err == nil {
		t.Error("short auth secret: want error")
	}
	if _, err := encrypt([]byte("x"), good[:30], auth, nil, nil); err == nil {
		t.Error("bad public key: want error")
	}
	if _, err := encrypt(make([]byte, MaxPayload+1), good, auth, nil, nil); err == nil {
		t.Error("long message: want error")
	}
}

// decrypt undoes encrypt with the browser's private key.
func decrypt(t *testing.T, sealed []byte, ua *ecdh.PrivateKey, auth []byte) []byte {
	t.Helper()
	salt := sealed[:16]
	if rs := binary.BigEndian.Uint32(sealed[16:20]); rs != recordSize {
		t.Fatalf("rs = %d", rs)
	}
	idlen := int(sealed[20])
	asPub, err := ecdh.P256().NewPublicKey(sealed[21 : 21+idlen])
	if err != nil {
		t.Fatal(err)
	}
	shared, _ := ua.ECDH(asPub)
	info := append(append([]byte("WebPush: info\x00"), ua.PublicKey().Bytes()...), asPub.Bytes()...)
	ikm, _ := hkdf.Key(sha256.New, shared, auth, string(info), 32)
	cek, _ := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	nonce, _ := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	block, _ := aes.NewCipher(cek)
	gcm, _ := cipher.NewGCM(block)
	plain, err := gcm.Open(nil, nonce, sealed[21+idlen:], nil)
	if err != nil {
		t.Fatal(err)
	}
	if plain[len(plain)-1] != 0x02 {
		t.Fatal("missing last-record delimiter")
	}
	return plain[:len(plain)-1]
}
