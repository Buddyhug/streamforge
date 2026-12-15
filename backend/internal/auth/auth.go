package auth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/streamforge/backend/internal/crypto"
	"golang.org/x/crypto/bcrypt"
)

// ErrInvalidCredentials is returned when login credentials do not match an active user.
var ErrInvalidCredentials = errors.New("invalid username or password")

// Claims represents the authenticated JWT payload.
type Claims struct {
	UserID   uuid.UUID `json:"uid"`
	Username string    `json:"username"`
	Role     string    `json:"role"`
	jwt.RegisteredClaims
}

// UserInfo is the public user payload returned by auth endpoints.
type UserInfo struct {
	ID         uuid.UUID `json:"id"`
	Username   string    `json:"username"`
	Role       string    `json:"role"`
	XCUsername string    `json:"xc_username"`
	XCPassword string    `json:"xc_password,omitempty"`
}

// Service handles JWT issuance, verification, password checking, and admin seeding.
type Service struct {
	pool      *pgxpool.Pool
	cipher    *crypto.Cipher
	jwtSecret []byte
	tokenTTL  time.Duration
}

// NewService constructs an Auth service.
func NewService(pool *pgxpool.Pool, cipher *crypto.Cipher, jwtSecret []byte) *Service {
	return &Service{
		pool:      pool,
		cipher:    cipher,
		jwtSecret: jwtSecret,
		tokenTTL:  24 * time.Hour,
	}
}

// HashPassword hashes a plaintext password with bcrypt.
func HashPassword(password string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// VerifyPassword compares a bcrypt hash with a plaintext candidate.
func VerifyPassword(hash, password string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

// GenerateToken issues a signed HS256 JWT for the given user.
func (s *Service) GenerateToken(user UserInfo) (string, time.Time, error) {
	expiresAt := time.Now().UTC().Add(s.tokenTTL)
	claims := Claims{
		UserID:   user.ID,
		Username: user.Username,
		Role:     user.Role,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   user.ID.String(),
			IssuedAt:  jwt.NewNumericDate(time.Now().UTC()),
			ExpiresAt: jwt.NewNumericDate(expiresAt),
		},
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := tok.SignedString(s.jwtSecret)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("signing jwt: %w", err)
	}
	return signed, expiresAt, nil
}

// ParseToken validates and parses an HS256 JWT string.
func (s *Service) ParseToken(tokenString string) (*Claims, error) {
	tok, err := jwt.ParseWithClaims(tokenString, &Claims{}, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
		return s.jwtSecret, nil
	})
	if err != nil {
		return nil, err
	}
	claims, ok := tok.Claims.(*Claims)
	if !ok || !tok.Valid {
		return nil, errors.New("invalid token claims")
	}
	return claims, nil
}

// SeedAdmin creates the initial admin user if no admin user exists yet.
func (s *Service) SeedAdmin(ctx context.Context, username, password string) error {
	if username == "" || password == "" {
		return nil
	}
	var exists bool
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE role = 'admin')`).Scan(&exists); err != nil {
		return fmt.Errorf("checking admin existence: %w", err)
	}
	if exists {
		return nil
	}

	hash, err := HashPassword(password)
	if err != nil {
		return fmt.Errorf("hashing admin password: %w", err)
	}

	xcPassBytes := make([]byte, 12)
	if _, err := rand.Read(xcPassBytes); err != nil {
		return fmt.Errorf("generating xc password: %w", err)
	}
	xcPassEnc, err := s.cipher.EncryptString(hex.EncodeToString(xcPassBytes))
	if err != nil {
		return fmt.Errorf("encrypting xc password: %w", err)
	}

	_, err = s.pool.Exec(ctx, `
		INSERT INTO users (username, password_hash, role, is_active, xc_username, xc_password_enc, max_connections)
		VALUES ($1, $2, 'admin', TRUE, $1, $3, 5)
		ON CONFLICT (username) DO NOTHING
	`, username, hash, xcPassEnc)
	if err != nil {
		return fmt.Errorf("seeding admin user: %w", err)
	}
	return nil
}

// Authenticate verifies username & password and returns UserInfo plus a fresh JWT.
func (s *Service) Authenticate(ctx context.Context, username, password string) (UserInfo, string, time.Time, error) {
	var user UserInfo
	var passwordHash string
	var isActive bool

	err := s.pool.QueryRow(ctx, `
		SELECT id, username, role, xc_username, password_hash, is_active
		FROM users
		WHERE username = $1
	`, username).Scan(&user.ID, &user.Username, &user.Role, &user.XCUsername, &passwordHash, &isActive)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return UserInfo{}, "", time.Time{}, ErrInvalidCredentials
		}
		return UserInfo{}, "", time.Time{}, fmt.Errorf("querying user: %w", err)
	}
	if !isActive || !VerifyPassword(passwordHash, password) {
		return UserInfo{}, "", time.Time{}, ErrInvalidCredentials
	}

	token, exp, err := s.GenerateToken(user)
	if err != nil {
		return UserInfo{}, "", time.Time{}, err
	}
	return user, token, exp, nil
}

// GetUserProfile loads the user's current profile including decrypted XC credentials.
func (s *Service) GetUserProfile(ctx context.Context, userID uuid.UUID) (UserInfo, error) {
	var user UserInfo
	var xcPassEnc []byte
	err := s.pool.QueryRow(ctx, `
		SELECT id, username, role, xc_username, xc_password_enc
		FROM users
		WHERE id = $1
	`, userID).Scan(&user.ID, &user.Username, &user.Role, &user.XCUsername, &xcPassEnc)
	if err != nil {
		return UserInfo{}, err
	}
	if len(xcPassEnc) > 0 && s.cipher != nil {
		if plain, decErr := s.cipher.DecryptString(xcPassEnc); decErr == nil {
			user.XCPassword = plain
		}
	}
	return user, nil
}

// ChangePassword verifies currentPassword and replaces the user's bcrypt password hash.
func (s *Service) ChangePassword(ctx context.Context, userID uuid.UUID, currentPassword, newPassword string) error {
	if len(newPassword) < 8 {
		return errors.New("new password must be at least 8 characters")
	}
	var currentHash string
	err := s.pool.QueryRow(ctx, `SELECT password_hash FROM users WHERE id = $1`, userID).Scan(&currentHash)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrInvalidCredentials
		}
		return fmt.Errorf("loading user password: %w", err)
	}
	if !VerifyPassword(currentHash, currentPassword) {
		return ErrInvalidCredentials
	}
	newHash, err := HashPassword(newPassword)
	if err != nil {
		return fmt.Errorf("hashing new password: %w", err)
	}
	_, err = s.pool.Exec(ctx, `
		UPDATE users
		SET password_hash = $2, updated_at = NOW()
		WHERE id = $1
	`, userID, newHash)
	return err
}

// RotateXCPassword generates a fresh 24-character hex Xtream Codes password, encrypts it at rest, and returns it.
func (s *Service) RotateXCPassword(ctx context.Context, userID uuid.UUID) (string, error) {
	raw := make([]byte, 12)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generating xc password: %w", err)
	}
	newPass := hex.EncodeToString(raw)
	enc, err := s.cipher.EncryptString(newPass)
	if err != nil {
		return "", fmt.Errorf("encrypting xc password: %w", err)
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE users
		SET xc_password_enc = $2, updated_at = NOW()
		WHERE id = $1
	`, userID, enc)
	if err != nil {
		return "", err
	}
	if tag.RowsAffected() == 0 {
		return "", pgx.ErrNoRows
	}
	return newPass, nil
}
