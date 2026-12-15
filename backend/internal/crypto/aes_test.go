package crypto

import (
	"bytes"
	"crypto/rand"
	"errors"
	"testing"
)

func randomKey(t *testing.T) []byte {
	t.Helper()
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		t.Fatalf("failed to generate key: %v", err)
	}
	return k
}

func TestCipherRoundTrip(t *testing.T) {
	c, err := NewCipher(randomKey(t))
	if err != nil {
		t.Fatalf("NewCipher failed: %v", err)
	}

	inputs := []string{
		"",
		"http://provider.example.com:8080/live/alice/s3cr3t/12345.ts",
		"oauth2_refresh_token_with_special_chars_!@#$%^&*()",
		"unicode-channel-日本語-📺",
	}

	for _, in := range inputs {
		ct, err := c.EncryptString(in)
		if err != nil {
			t.Fatalf("EncryptString(%q) failed: %v", in, err)
		}
		if len(in) > 0 && bytes.Contains(ct, []byte(in)) {
			t.Fatalf("ciphertext unexpectedly contains plaintext")
		}
		out, err := c.DecryptString(ct)
		if err != nil {
			t.Fatalf("DecryptString failed: %v", err)
		}
		if out != in {
			t.Fatalf("round-trip mismatch: got %q, want %q", out, in)
		}
	}
}

func TestCipherUniqueNonce(t *testing.T) {
	c, err := NewCipher(randomKey(t))
	if err != nil {
		t.Fatalf("NewCipher failed: %v", err)
	}
	ct1, err := c.EncryptString("same-secret")
	if err != nil {
		t.Fatalf("first encrypt failed: %v", err)
	}
	ct2, err := c.EncryptString("same-secret")
	if err != nil {
		t.Fatalf("second encrypt failed: %v", err)
	}
	if bytes.Equal(ct1, ct2) {
		t.Fatalf("expected different ciphertexts for identical plaintexts due to random nonce")
	}
}

func TestCipherTamperAndWrongKey(t *testing.T) {
	c1, _ := NewCipher(randomKey(t))
	c2, _ := NewCipher(randomKey(t))

	ct, err := c1.EncryptString("top-secret-password")
	if err != nil {
		t.Fatalf("encrypt failed: %v", err)
	}

	// Wrong key must fail.
	if _, err := c2.DecryptString(ct); !errors.Is(err, ErrInvalidCiphertext) {
		t.Fatalf("expected ErrInvalidCiphertext for wrong key, got %v", err)
	}

	// Bit flip must fail.
	tampered := append([]byte(nil), ct...)
	tampered[len(tampered)-1] ^= 0xFF
	if _, err := c1.DecryptString(tampered); !errors.Is(err, ErrInvalidCiphertext) {
		t.Fatalf("expected ErrInvalidCiphertext for tampered ciphertext, got %v", err)
	}

	// Short input must fail.
	if _, err := c1.Decrypt([]byte("short")); !errors.Is(err, ErrInvalidCiphertext) {
		t.Fatalf("expected ErrInvalidCiphertext for short input, got %v", err)
	}
}

func TestNewCipherRejectsInvalidKeyLength(t *testing.T) {
	if _, err := NewCipher([]byte("too-short")); err == nil {
		t.Fatalf("expected error for invalid key length")
	}
}
