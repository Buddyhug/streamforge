package users

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/streamforge/backend/internal/auth"
	"github.com/streamforge/backend/internal/crypto"
)

// User represents a multi-user account with its XC credentials and assignments.
type User struct {
	ID             uuid.UUID        `json:"id"`
	Username       string           `json:"username"`
	Email          *string          `json:"email"`
	Role           string           `json:"role"`
	IsActive       bool             `json:"is_active"`
	XCUsername     string           `json:"xc_username"`
	XCPassword     string           `json:"xc_password"`
	MaxConnections int              `json:"max_connections"`
	ExpiresAt      *time.Time       `json:"expires_at"`
	Layouts        []UserLayout     `json:"layouts"`
	Credentials    []UserCredential `json:"credentials"`
	CreatedAt      time.Time        `json:"created_at"`
}

// UserLayout links a user to a curated layout and optional upstream VOD/Series source.
type UserLayout struct {
	ID                uuid.UUID  `json:"id"`
	UserID            uuid.UUID  `json:"user_id"`
	LayoutID          uuid.UUID  `json:"layout_id"`
	LayoutName        string     `json:"layout_name"`
	IsPrimaryXC       bool       `json:"is_primary_xc"`
	VODSourceID       *uuid.UUID `json:"vod_source_id"`
	AllowedVODCats    []string   `json:"allowed_vod_cats"`
	AllowedSeriesCats []string   `json:"allowed_series_cats"`
	ProxyStreams      bool       `json:"proxy_streams"`
}

// UserCredential represents a per-user upstream IPTV credential override (password redacted in list view).
type UserCredential struct {
	ID         uuid.UUID `json:"id"`
	UserID     uuid.UUID `json:"user_id"`
	SourceID   uuid.UUID `json:"source_id"`
	SourceName string    `json:"source_name"`
	Username   string    `json:"username"`
	HasPass    bool      `json:"has_password"`
}

// CreateUserInput defines payload for creating a new end-user or admin.
type CreateUserInput struct {
	Username       string     `json:"username"`
	Email          *string    `json:"email"`
	Password       string     `json:"password"`
	Role           string     `json:"role"`
	XCUsername     string     `json:"xc_username"`
	XCPassword     string     `json:"xc_password"`
	MaxConnections int        `json:"max_connections"`
	ExpiresAt      *time.Time `json:"expires_at"`
}

// UpdateUserInput defines mutable fields when updating a user.
type UpdateUserInput struct {
	Email          *string    `json:"email"`
	Password       *string    `json:"password"`
	Role           *string    `json:"role"`
	IsActive       *bool      `json:"is_active"`
	XCUsername     *string    `json:"xc_username"`
	XCPassword     *string    `json:"xc_password"`
	MaxConnections *int       `json:"max_connections"`
	ExpiresAt      *time.Time `json:"expires_at"`
}

// AssignLayoutInput maps a layout (and optional VOD/Series passthrough config) to a user.
type AssignLayoutInput struct {
	LayoutID          uuid.UUID  `json:"layout_id"`
	IsPrimaryXC       bool       `json:"is_primary_xc"`
	VODSourceID       *uuid.UUID `json:"vod_source_id"`
	AllowedVODCats    []string   `json:"allowed_vod_cats"`
	AllowedSeriesCats []string   `json:"allowed_series_cats"`
	ProxyStreams      bool       `json:"proxy_streams"`
}

// Service manages multi-user accounts, layout assignments, and per-user upstream credentials.
type Service struct {
	pool   *pgxpool.Pool
	cipher *crypto.Cipher
}

// NewService creates a users Service.
func NewService(pool *pgxpool.Pool, cipher *crypto.Cipher) *Service {
	return &Service{pool: pool, cipher: cipher}
}

func (s *Service) ListUsers(ctx context.Context) ([]User, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, username, email, role, is_active, xc_username, xc_password_enc, max_connections, expires_at, created_at
		FROM users
		ORDER BY created_at ASC
	`)
	if err != nil {
		return nil, fmt.Errorf("listing users: %w", err)
	}
	defer rows.Close()

	out := make([]User, 0)
	for rows.Next() {
		var u User
		var xcPassEnc []byte
		if err := rows.Scan(
			&u.ID, &u.Username, &u.Email, &u.Role, &u.IsActive,
			&u.XCUsername, &xcPassEnc, &u.MaxConnections, &u.ExpiresAt, &u.CreatedAt,
		); err != nil {
			return nil, err
		}
		if plain, err := s.cipher.DecryptString(xcPassEnc); err == nil {
			u.XCPassword = plain
		}
		u.Layouts = []UserLayout{}
		u.Credentials = []UserCredential{}
		out = append(out, u)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for i := range out {
		layouts, err := s.ListUserLayouts(ctx, out[i].ID)
		if err == nil {
			out[i].Layouts = layouts
		}
		creds, err := s.ListUserCredentials(ctx, out[i].ID)
		if err == nil {
			out[i].Credentials = creds
		}
	}
	return out, nil
}

func (s *Service) CreateUser(ctx context.Context, in CreateUserInput) (*User, error) {
	in.Username = strings.TrimSpace(in.Username)
	if in.Username == "" || strings.TrimSpace(in.Password) == "" {
		return nil, fmt.Errorf("username and password are required")
	}
	if in.Role == "" {
		in.Role = "user"
	}
	if in.Role != "admin" && in.Role != "user" {
		return nil, fmt.Errorf("role must be admin or user")
	}
	if in.XCUsername == "" {
		in.XCUsername = in.Username
	}
	if in.XCPassword == "" {
		buf := make([]byte, 10)
		_, _ = rand.Read(buf)
		in.XCPassword = hex.EncodeToString(buf)
	}
	if in.MaxConnections <= 0 {
		in.MaxConnections = 2
	}

	passHash, err := auth.HashPassword(in.Password)
	if err != nil {
		return nil, fmt.Errorf("hashing password: %w", err)
	}
	xcPassEnc, err := s.cipher.EncryptString(in.XCPassword)
	if err != nil {
		return nil, fmt.Errorf("encrypting xc password: %w", err)
	}

	var u User
	err = s.pool.QueryRow(ctx, `
		INSERT INTO users (
			username, email, password_hash, role, is_active,
			xc_username, xc_password_enc, max_connections, expires_at
		)
		VALUES ($1, $2, $3, $4, TRUE, $5, $6, $7, $8)
		RETURNING id, username, email, role, is_active, xc_username, max_connections, expires_at, created_at
	`, in.Username, in.Email, passHash, in.Role, in.XCUsername, xcPassEnc, in.MaxConnections, in.ExpiresAt).Scan(
		&u.ID, &u.Username, &u.Email, &u.Role, &u.IsActive,
		&u.XCUsername, &u.MaxConnections, &u.ExpiresAt, &u.CreatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("creating user: %w", err)
	}
	u.XCPassword = in.XCPassword
	u.Layouts = []UserLayout{}
	u.Credentials = []UserCredential{}
	return &u, nil
}

func (s *Service) UpdateUser(ctx context.Context, userID uuid.UUID, in UpdateUserInput) error {
	var passHash *string
	if in.Password != nil && strings.TrimSpace(*in.Password) != "" {
		h, err := auth.HashPassword(*in.Password)
		if err != nil {
			return err
		}
		passHash = &h
	}
	var xcPassEnc []byte
	if in.XCPassword != nil && strings.TrimSpace(*in.XCPassword) != "" {
		enc, err := s.cipher.EncryptString(*in.XCPassword)
		if err != nil {
			return err
		}
		xcPassEnc = enc
	}

	_, err := s.pool.Exec(ctx, `
		UPDATE users
		SET
			email           = COALESCE($2, email),
			password_hash   = COALESCE($3, password_hash),
			role            = COALESCE($4, role),
			is_active       = COALESCE($5, is_active),
			xc_username     = COALESCE($6, xc_username),
			xc_password_enc = COALESCE($7, xc_password_enc),
			max_connections = COALESCE($8, max_connections),
			expires_at      = COALESCE($9, expires_at),
			updated_at      = NOW()
		WHERE id = $1
	`, userID, in.Email, passHash, in.Role, in.IsActive, in.XCUsername, xcPassEnc, in.MaxConnections, in.ExpiresAt)
	return err
}

func (s *Service) DeleteUser(ctx context.Context, userID uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, userID)
	return err
}

func (s *Service) ListUserLayouts(ctx context.Context, userID uuid.UUID) ([]UserLayout, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT ul.id, ul.user_id, ul.layout_id, l.name, ul.is_primary_xc,
		       ul.vod_source_id, ul.allowed_vod_cats, ul.allowed_series_cats, ul.proxy_streams
		FROM user_layouts ul
		JOIN layouts l ON l.id = ul.layout_id
		WHERE ul.user_id = $1
		ORDER BY ul.is_primary_xc DESC, l.name ASC
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]UserLayout, 0)
	for rows.Next() {
		var item UserLayout
		if err := rows.Scan(
			&item.ID, &item.UserID, &item.LayoutID, &item.LayoutName, &item.IsPrimaryXC,
			&item.VODSourceID, &item.AllowedVODCats, &item.AllowedSeriesCats, &item.ProxyStreams,
		); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Service) AssignLayout(ctx context.Context, userID uuid.UUID, in AssignLayoutInput) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if in.IsPrimaryXC {
		_, _ = tx.Exec(ctx, `UPDATE user_layouts SET is_primary_xc = FALSE WHERE user_id = $1`, userID)
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO user_layouts (
			user_id, layout_id, is_primary_xc, vod_source_id,
			allowed_vod_cats, allowed_series_cats, proxy_streams
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (user_id, layout_id) DO UPDATE SET
			is_primary_xc       = EXCLUDED.is_primary_xc,
			vod_source_id       = EXCLUDED.vod_source_id,
			allowed_vod_cats    = EXCLUDED.allowed_vod_cats,
			allowed_series_cats = EXCLUDED.allowed_series_cats,
			proxy_streams       = EXCLUDED.proxy_streams
	`, userID, in.LayoutID, in.IsPrimaryXC, in.VODSourceID, in.AllowedVODCats, in.AllowedSeriesCats, in.ProxyStreams)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Service) UnassignLayout(ctx context.Context, userID, layoutID uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM user_layouts WHERE user_id = $1 AND layout_id = $2`, userID, layoutID)
	return err
}

func (s *Service) ListUserCredentials(ctx context.Context, userID uuid.UUID) ([]UserCredential, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT usc.id, usc.user_id, usc.source_id, src.name, usc.username_enc
		FROM user_source_credentials usc
		JOIN sources src ON src.id = usc.source_id
		WHERE usc.user_id = $1
		ORDER BY src.name ASC
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]UserCredential, 0)
	for rows.Next() {
		var item UserCredential
		var userEnc []byte
		if err := rows.Scan(&item.ID, &item.UserID, &item.SourceID, &item.SourceName, &userEnc); err != nil {
			return nil, err
		}
		if plain, err := s.cipher.DecryptString(userEnc); err == nil {
			item.Username = plain
		}
		item.HasPass = true
		out = append(out, item)
	}
	return out, rows.Err()
}

// UpsertSourceCredential stores encrypted per-user upstream credentials for a specific source.
func (s *Service) UpsertSourceCredential(ctx context.Context, userID, sourceID uuid.UUID, username, password string) error {
	if strings.TrimSpace(username) == "" || strings.TrimSpace(password) == "" {
		return fmt.Errorf("username and password are required")
	}
	userEnc, err := s.cipher.EncryptString(strings.TrimSpace(username))
	if err != nil {
		return err
	}
	passEnc, err := s.cipher.EncryptString(strings.TrimSpace(password))
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO user_source_credentials (user_id, source_id, username_enc, password_enc)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (user_id, source_id) DO UPDATE SET
			username_enc = EXCLUDED.username_enc,
			password_enc = EXCLUDED.password_enc
	`, userID, sourceID, userEnc, passEnc)
	return err
}

func (s *Service) DeleteSourceCredential(ctx context.Context, userID, sourceID uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM user_source_credentials WHERE user_id = $1 AND source_id = $2`, userID, sourceID)
	return err
}
