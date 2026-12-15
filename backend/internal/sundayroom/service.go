package sundayroom

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/streamforge/backend/internal/crypto"
)

type Service struct {
	pool   *pgxpool.Pool
	cipher *crypto.Cipher
}

type DestinationView struct {
	ID              uuid.UUID  `json:"id"`
	Name            string     `json:"name"`
	Endpoint        string     `json:"endpoint"`
	LastRevision    *string    `json:"last_revision,omitempty"`
	LastStatus      *string    `json:"last_status,omitempty"`
	LastMessage     *string    `json:"last_message,omitempty"`
	LastPublishedAt *time.Time `json:"last_published_at,omitempty"`
}

func NewService(pool *pgxpool.Pool, cipher *crypto.Cipher) *Service {
	return &Service{pool: pool, cipher: cipher}
}

func (s *Service) CreateDestination(ctx context.Context, name, endpoint, credential string) (DestinationView, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return DestinationView{}, fmt.Errorf("destination name is required")
	}
	if err := ValidateEndpoint(endpoint); err != nil {
		return DestinationView{}, err
	}
	credentialEnc, err := s.cipher.EncryptString(credential)
	if err != nil {
		return DestinationView{}, fmt.Errorf("encrypt destination credential: %w", err)
	}
	var view DestinationView
	err = s.pool.QueryRow(ctx, `
		INSERT INTO sundayroom_destinations (name, endpoint, credential_enc)
		VALUES ($1, $2, $3)
		RETURNING id, name, endpoint, last_revision, last_status, last_message, last_published_at
	`, name, strings.TrimRight(endpoint, "/"), credentialEnc).Scan(
		&view.ID, &view.Name, &view.Endpoint, &view.LastRevision, &view.LastStatus, &view.LastMessage, &view.LastPublishedAt,
	)
	if err != nil {
		return DestinationView{}, fmt.Errorf("create SundayRoom destination: %w", err)
	}
	return view, nil
}

func (s *Service) ListDestinations(ctx context.Context) ([]DestinationView, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, name, endpoint, last_revision, last_status, last_message, last_published_at
		FROM sundayroom_destinations ORDER BY updated_at DESC
	`)
	if err != nil {
		return nil, fmt.Errorf("list SundayRoom destinations: %w", err)
	}
	defer rows.Close()
	var destinations []DestinationView
	for rows.Next() {
		var view DestinationView
		if err := rows.Scan(&view.ID, &view.Name, &view.Endpoint, &view.LastRevision, &view.LastStatus, &view.LastMessage, &view.LastPublishedAt); err != nil {
			return nil, fmt.Errorf("scan SundayRoom destination: %w", err)
		}
		destinations = append(destinations, view)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate SundayRoom destinations: %w", err)
	}
	return destinations, nil
}

func (s *Service) Credential(ctx context.Context, id uuid.UUID) (DestinationView, string, error) {
	var view DestinationView
	var encrypted []byte
	err := s.pool.QueryRow(ctx, `
		SELECT id, name, endpoint, credential_enc, last_revision, last_status, last_message, last_published_at
		FROM sundayroom_destinations WHERE id = $1
	`, id).Scan(&view.ID, &view.Name, &view.Endpoint, &encrypted, &view.LastRevision, &view.LastStatus, &view.LastMessage, &view.LastPublishedAt)
	if err != nil {
		return DestinationView{}, "", fmt.Errorf("load SundayRoom destination: %w", err)
	}
	credential, err := s.cipher.DecryptString(encrypted)
	if err != nil {
		return DestinationView{}, "", fmt.Errorf("decrypt SundayRoom credential: %w", err)
	}
	return view, credential, nil
}

func (s *Service) RecordAcknowledgement(ctx context.Context, id uuid.UUID, ack Acknowledgement, publishedAt time.Time) error {
	if ack.Status != StatusAccepted && ack.Status != StatusRejected && ack.Status != StatusSuperseded {
		return fmt.Errorf("invalid acknowledgement status %q", ack.Status)
	}
	_, err := s.pool.Exec(ctx, `
		UPDATE sundayroom_destinations
		SET last_revision = $2, last_status = $3, last_message = $4, last_published_at = $5, updated_at = NOW()
		WHERE id = $1
	`, id, ack.Revision, ack.Status, ack.Message, publishedAt)
	if err != nil {
		return fmt.Errorf("record SundayRoom acknowledgement: %w", err)
	}
	return nil
}

func (s *Service) DeleteDestination(ctx context.Context, id uuid.UUID) error {
	result, err := s.pool.Exec(ctx, `DELETE FROM sundayroom_destinations WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("delete SundayRoom destination: %w", err)
	}
	if result.RowsAffected() == 0 {
		return fmt.Errorf("SundayRoom destination not found")
	}
	return nil
}

func (s *Service) Publish(ctx context.Context, id uuid.UUID, manifest Manifest, attempts int, delay time.Duration) (Acknowledgement, error) {
	view, credential, err := s.Credential(ctx, id)
	if err != nil {
		return Acknowledgement{}, err
	}
	ack, err := (Publisher{BaseURL: view.Endpoint}).PublishWithRetry(ctx, manifest, credential, attempts, delay)
	if err != nil {
		return Acknowledgement{}, err
	}
	if err := s.RecordAcknowledgement(ctx, id, ack, manifest.PublishedAt); err != nil {
		return Acknowledgement{}, err
	}
	return ack, nil
}
