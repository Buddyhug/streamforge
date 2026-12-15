package auth

import (
	"testing"

	"github.com/google/uuid"
)

func TestPasswordHashAndVerify(t *testing.T) {
	hash, err := HashPassword("super-secret-pass")
	if err != nil {
		t.Fatalf("HashPassword failed: %v", err)
	}
	if !VerifyPassword(hash, "super-secret-pass") {
		t.Fatalf("VerifyPassword returned false for matching password")
	}
	if VerifyPassword(hash, "wrong-pass") {
		t.Fatalf("VerifyPassword returned true for wrong password")
	}
}

func TestJWTRoundTrip(t *testing.T) {
	svc := NewService(nil, nil, []byte("0123456789abcdef0123456789abcdef"))
	u := UserInfo{
		ID:         uuid.New(),
		Username:   "admin",
		Role:       "admin",
		XCUsername: "admin",
	}
	token, exp, err := svc.GenerateToken(u)
	if err != nil {
		t.Fatalf("GenerateToken failed: %v", err)
	}
	if token == "" || exp.IsZero() {
		t.Fatalf("expected non-empty token and expiration")
	}

	claims, err := svc.ParseToken(token)
	if err != nil {
		t.Fatalf("ParseToken failed: %v", err)
	}
	if claims.UserID != u.ID || claims.Username != u.Username || claims.Role != u.Role {
		t.Fatalf("claims mismatch: got %+v, want %+v", claims, u)
	}

	otherSvc := NewService(nil, nil, []byte("fedcba9876543210fedcba9876543210"))
	if _, err := otherSvc.ParseToken(token); err == nil {
		t.Fatalf("expected token verification to fail with different secret")
	}
}
