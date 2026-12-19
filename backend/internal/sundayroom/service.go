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

type PublishHistoryView struct {
	ID           uuid.UUID `json:"id"`
	Revision     string    `json:"revision"`
	Idempotency  string    `json:"idempotency_key"`
	Status       string    `json:"status"`
	Message      string    `json:"message,omitempty"`
	ChannelCount int       `json:"channel_count"`
	PublishedAt  time.Time `json:"published_at"`
	CreatedAt    time.Time `json:"created_at"`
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
	return s.RecordAcknowledgementWithChannelCount(ctx, id, ack, publishedAt, 0)
}

func (s *Service) RecordAcknowledgementWithChannelCount(ctx context.Context, id uuid.UUID, ack Acknowledgement, publishedAt time.Time, channelCount int) error {
	if ack.Status != StatusAccepted && ack.Status != StatusRejected && ack.Status != StatusSuperseded {
		return fmt.Errorf("invalid acknowledgement status %q", ack.Status)
	}
	if channelCount < 0 {
		return fmt.Errorf("channel count cannot be negative")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin SundayRoom acknowledgement transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	result, err := tx.Exec(ctx, `
		UPDATE sundayroom_destinations
		SET last_revision = $2, last_status = $3, last_message = $4, last_published_at = $5, updated_at = NOW()
		WHERE id = $1
	`, id, ack.Revision, ack.Status, ack.Message, publishedAt)
	if err != nil {
		return fmt.Errorf("record SundayRoom acknowledgement: %w", err)
	}
	if result.RowsAffected() == 0 {
		return fmt.Errorf("SundayRoom destination not found")
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO sundayroom_publish_history
			(destination_id, revision, idempotency_key, status, message, channel_count, published_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
	`, id, ack.Revision, ack.Idempotency, ack.Status, ack.Message, channelCount, publishedAt); err != nil {
		return fmt.Errorf("record SundayRoom publish history: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit SundayRoom acknowledgement: %w", err)
	}
	return nil
}

func normalizeHistoryLimit(limit int) int {
	if limit <= 0 {
		return 20
	}
	if limit > 100 {
		return 100
	}
	return limit
}

func (s *Service) ListPublishHistory(ctx context.Context, id uuid.UUID, limit int) ([]PublishHistoryView, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, revision, idempotency_key, status, message, channel_count, published_at, created_at
		FROM sundayroom_publish_history
		WHERE destination_id = $1
		ORDER BY created_at DESC
		LIMIT $2
	`, id, normalizeHistoryLimit(limit))
	if err != nil {
		return nil, fmt.Errorf("list SundayRoom publish history: %w", err)
	}
	defer rows.Close()

	history := make([]PublishHistoryView, 0)
	for rows.Next() {
		var item PublishHistoryView
		if err := rows.Scan(&item.ID, &item.Revision, &item.Idempotency, &item.Status, &item.Message, &item.ChannelCount, &item.PublishedAt, &item.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan SundayRoom publish history: %w", err)
		}
		history = append(history, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate SundayRoom publish history: %w", err)
	}
	return history, nil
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
	if err := s.RecordAcknowledgementWithChannelCount(ctx, id, ack, manifest.PublishedAt, len(manifest.Channels)); err != nil {
		return Acknowledgement{}, err
	}
	return ack, nil
}
