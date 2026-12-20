package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/streamforge/backend/internal/crypto"
)

// Supported event types for notification webhooks.
const (
	EventSyncFailed    = "sync_failed"
	EventSyncCompleted = "sync_completed"
	EventHealthOffline = "health_offline"
	EventCloudPushed   = "cloud_pushed"
)

// WebhookDTO is the safe public representation of a notification webhook (secrets redacted).
type WebhookDTO struct {
	ID             uuid.UUID  `json:"id"`
	Name           string     `json:"name"`
	Provider       string     `json:"provider"` // discord | telegram | webhook
	TelegramChatID *string    `json:"telegram_chat_id"`
	Events         []string   `json:"events"`
	IsEnabled      bool       `json:"is_enabled"`
	LastSentAt     *time.Time `json:"last_sent_at"`
	LastError      *string    `json:"last_error"`
	CreatedAt      time.Time  `json:"created_at"`
}

// CreateWebhookInput holds fields for creating a new alert channel.
type CreateWebhookInput struct {
	Name           string   `json:"name"`
	Provider       string   `json:"provider"`
	WebhookURL     string   `json:"webhook_url"` // Discord/generic URL, or Telegram bot token
	TelegramChatID string   `json:"telegram_chat_id"`
	Events         []string `json:"events"`
}

// UpdateWebhookInput holds mutable fields for an existing alert channel.
type UpdateWebhookInput struct {
	Name           *string   `json:"name"`
	WebhookURL     *string   `json:"webhook_url"`
	TelegramChatID *string   `json:"telegram_chat_id"`
	Events         *[]string `json:"events"`
	IsEnabled      *bool     `json:"is_enabled"`
}

// Service manages encrypted notification webhooks and dispatches real-time alerts.
type Service struct {
	pool           *pgxpool.Pool
	cipher         *crypto.Cipher
	httpClient     *http.Client
	telegramAPIURL string // overridable for tests
}

// NewService constructs a notification Service.
func NewService(pool *pgxpool.Pool, cipher *crypto.Cipher) *Service {
	return &Service{
		pool:           pool,
		cipher:         cipher,
		httpClient:     newNotifyHTTPClient(),
		telegramAPIURL: "https://api.telegram.org",
	}
}

// SetTelegramBaseURL overrides the Telegram Bot API host (used in automated tests).
func (s *Service) SetTelegramBaseURL(u string) {
	s.telegramAPIURL = strings.TrimRight(u, "/")
}

// SetHTTPClientForTests overrides the guarded outbound client for deterministic
// integration tests. Production code should always use NewService's client.
func (s *Service) SetHTTPClientForTests(client *http.Client) {
	if client != nil {
		s.httpClient = client
	}
}

// ListWebhooks returns all configured notification webhooks with secrets redacted.
func (s *Service) ListWebhooks(ctx context.Context) ([]WebhookDTO, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, name, provider, telegram_chat_id, events, is_enabled, last_sent_at, last_error, created_at
		FROM notification_webhooks
		ORDER BY created_at DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]WebhookDTO, 0)
	for rows.Next() {
		var dto WebhookDTO
		if err := rows.Scan(
			&dto.ID, &dto.Name, &dto.Provider, &dto.TelegramChatID,
			&dto.Events, &dto.IsEnabled, &dto.LastSentAt, &dto.LastError, &dto.CreatedAt,
		); err != nil {
			return nil, err
		}
		if dto.Events == nil {
			dto.Events = []string{}
		}
		out = append(out, dto)
	}
	return out, nil
}

// CreateWebhook validates, encrypts, and stores a new alert webhook.
func (s *Service) CreateWebhook(ctx context.Context, in CreateWebhookInput) (WebhookDTO, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.Provider = strings.TrimSpace(strings.ToLower(in.Provider))
	in.WebhookURL = strings.TrimSpace(in.WebhookURL)
	in.TelegramChatID = strings.TrimSpace(in.TelegramChatID)

	if in.Name == "" || in.WebhookURL == "" {
		return WebhookDTO{}, errors.New("name and webhook_url (or bot token) are required")
	}
	if in.Provider != "discord" && in.Provider != "telegram" && in.Provider != "webhook" {
		return WebhookDTO{}, errors.New("provider must be discord, telegram, or webhook")
	}
	if in.Provider != "telegram" {
		if err := validateWebhookURL(in.WebhookURL); err != nil {
			return WebhookDTO{}, err
		}
	}
	if in.Provider == "telegram" && in.TelegramChatID == "" {
		return WebhookDTO{}, errors.New("telegram_chat_id is required for telegram alerts")
	}
	if len(in.Events) == 0 {
		in.Events = []string{EventSyncFailed, EventHealthOffline, EventCloudPushed}
	}

	enc, err := s.cipher.EncryptString(in.WebhookURL)
	if err != nil {
		return WebhookDTO{}, fmt.Errorf("encrypting webhook secret: %w", err)
	}

	var chatPtr *string
	if in.TelegramChatID != "" {
		chatPtr = &in.TelegramChatID
	}

	var dto WebhookDTO
	err = s.pool.QueryRow(ctx, `
		INSERT INTO notification_webhooks (name, provider, webhook_url_enc, telegram_chat_id, events, is_enabled)
		VALUES ($1, $2, $3, $4, $5, TRUE)
		RETURNING id, name, provider, telegram_chat_id, events, is_enabled, last_sent_at, last_error, created_at
	`, in.Name, in.Provider, enc, chatPtr, in.Events).Scan(
		&dto.ID, &dto.Name, &dto.Provider, &dto.TelegramChatID,
		&dto.Events, &dto.IsEnabled, &dto.LastSentAt, &dto.LastError, &dto.CreatedAt,
	)
	return dto, err
}

// UpdateWebhook updates an existing webhook configuration.
func (s *Service) UpdateWebhook(ctx context.Context, id uuid.UUID, in UpdateWebhookInput) (WebhookDTO, error) {
	var enc []byte
	var updateEnc bool
	if in.WebhookURL != nil && strings.TrimSpace(*in.WebhookURL) != "" {
		var provider string
		if err := s.pool.QueryRow(ctx, `SELECT provider FROM notification_webhooks WHERE id = $1`, id).Scan(&provider); err != nil {
			return WebhookDTO{}, errors.New("webhook not found")
		}
		secret := strings.TrimSpace(*in.WebhookURL)
		if provider != "telegram" {
			if err := validateWebhookURL(secret); err != nil {
				return WebhookDTO{}, err
			}
		}
		var err error
		enc, err = s.cipher.EncryptString(secret)
		if err != nil {
			return WebhookDTO{}, err
		}
		updateEnc = true
	}

	var eventsVal []string
	var hasEvents bool
	if in.Events != nil {
		eventsVal = *in.Events
		hasEvents = true
	}

	var dto WebhookDTO
	err := s.pool.QueryRow(ctx, `
		UPDATE notification_webhooks
		SET
			name             = COALESCE($2, name),
			webhook_url_enc  = CASE WHEN $3 THEN $4 ELSE webhook_url_enc END,
			telegram_chat_id = COALESCE($5, telegram_chat_id),
			events           = CASE WHEN $6 THEN $7 ELSE events END,
			is_enabled       = COALESCE($8, is_enabled),
			updated_at       = NOW()
		WHERE id = $1
		RETURNING id, name, provider, telegram_chat_id, events, is_enabled, last_sent_at, last_error, created_at
	`, id, in.Name, updateEnc, enc, in.TelegramChatID, hasEvents, eventsVal, in.IsEnabled).Scan(
		&dto.ID, &dto.Name, &dto.Provider, &dto.TelegramChatID,
		&dto.Events, &dto.IsEnabled, &dto.LastSentAt, &dto.LastError, &dto.CreatedAt,
	)
	return dto, err
}

// DeleteWebhook removes a configured webhook.
func (s *Service) DeleteWebhook(ctx context.Context, id uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM notification_webhooks WHERE id = $1`, id)
	return err
}

// SendTest sends an immediate verification message to a single webhook and returns any delivery error.
func (s *Service) SendTest(ctx context.Context, id uuid.UUID) error {
	var (
		name     string
		provider string
		urlEnc   []byte
		chatID   *string
	)
	err := s.pool.QueryRow(ctx, `
		SELECT name, provider, webhook_url_enc, telegram_chat_id
		FROM notification_webhooks
		WHERE id = $1
	`, id).Scan(&name, &provider, &urlEnc, &chatID)
	if err != nil {
		return errors.New("webhook not found")
	}

	secret, err := s.cipher.DecryptString(urlEnc)
	if err != nil {
		return errors.New("failed to decrypt webhook secret")
	}
	chat := ""
	if chatID != nil {
		chat = *chatID
	}

	sendErr := s.deliver(ctx, provider, secret, chat, "test", "StreamForge Alert Test", fmt.Sprintf("Test notification delivered successfully to \"%s\".", name), map[string]string{
		"Status": "Connected",
		"Time":   time.Now().UTC().Format(time.RFC3339),
	})
	s.recordDelivery(ctx, id, sendErr)
	return sendErr
}

// Dispatch broadcasts an alert asynchronously (or synchronously via DispatchSync) to every enabled webhook subscribed to event.
func (s *Service) Dispatch(ctx context.Context, event, title, message string, fields map[string]string) {
	go func() {
		bgCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_ = s.DispatchSync(bgCtx, event, title, message, fields)
	}()
}

// DispatchSync synchronously sends an alert to every enabled webhook subscribed to event.
func (s *Service) DispatchSync(ctx context.Context, event, title, message string, fields map[string]string) int {
	rows, err := s.pool.Query(ctx, `
		SELECT id, provider, webhook_url_enc, telegram_chat_id
		FROM notification_webhooks
		WHERE is_enabled = TRUE AND $1 = ANY(events)
	`, event)
	if err != nil {
		return 0
	}
	defer rows.Close()

	type target struct {
		id       uuid.UUID
		provider string
		urlEnc   []byte
		chatID   *string
	}
	var targets []target
	for rows.Next() {
		var t target
		if rows.Scan(&t.id, &t.provider, &t.urlEnc, &t.chatID) == nil {
			targets = append(targets, t)
		}
	}

	sent := 0
	for _, t := range targets {
		secret, err := s.cipher.DecryptString(t.urlEnc)
		if err != nil {
			s.recordDelivery(ctx, t.id, err)
			continue
		}
		chat := ""
		if t.chatID != nil {
			chat = *t.chatID
		}
		if err := s.deliver(ctx, t.provider, secret, chat, event, title, message, fields); err != nil {
			slog.Warn("webhook alert delivery failed", "webhook_id", t.id, "provider", t.provider, "error", err)
			s.recordDelivery(ctx, t.id, err)
		} else {
			s.recordDelivery(ctx, t.id, nil)
			sent++
		}
	}
	return sent
}

func (s *Service) recordDelivery(ctx context.Context, id uuid.UUID, sendErr error) {
	if sendErr != nil {
		msg := sendErr.Error()
		_, _ = s.pool.Exec(ctx, `
			UPDATE notification_webhooks SET last_error = $2, updated_at = NOW() WHERE id = $1
		`, id, msg)
		return
	}
	_, _ = s.pool.Exec(ctx, `
		UPDATE notification_webhooks SET last_sent_at = NOW(), last_error = NULL, updated_at = NOW() WHERE id = $1
	`, id)
}

func (s *Service) deliver(ctx context.Context, provider, secret, chatID, event, title, message string, fields map[string]string) error {
	var (
		targetURL string
		bodyBytes []byte
		err       error
	)

	switch provider {
	case "discord":
		targetURL = secret
		color := 0x6366f1 // indigo
		switch event {
		case EventSyncFailed, EventHealthOffline:
			color = 0xef4444 // red
		case EventSyncCompleted, EventCloudPushed, "test":
			color = 0x10b981 // emerald
		}
		embedFields := make([]map[string]any, 0, len(fields))
		for k, v := range fields {
			embedFields = append(embedFields, map[string]any{
				"name":   k,
				"value":  v,
				"inline": true,
			})
		}
		payload := map[string]any{
			"username": "StreamForge Alerts",
			"embeds": []map[string]any{
				{
					"title":       title,
					"description": message,
					"color":       color,
					"fields":      embedFields,
					"timestamp":   time.Now().UTC().Format(time.RFC3339),
				},
			},
		}
		bodyBytes, err = json.Marshal(payload)

	case "telegram":
		targetURL = fmt.Sprintf("%s/bot%s/sendMessage", s.telegramAPIURL, secret)
		var b strings.Builder
		b.WriteString("<b>")
		b.WriteString(htmlEscape(title))
		b.WriteString("</b>\n")
		b.WriteString(htmlEscape(message))
		for k, v := range fields {
			b.WriteString("\n• <b>")
			b.WriteString(htmlEscape(k))
			b.WriteString(":</b> ")
			b.WriteString(htmlEscape(v))
		}
		payload := map[string]any{
			"chat_id":    chatID,
			"text":       b.String(),
			"parse_mode": "HTML",
		}
		bodyBytes, err = json.Marshal(payload)

	default: // generic webhook
		targetURL = secret
		payload := map[string]any{
			"source":    "streamforge",
			"event":     event,
			"title":     title,
			"message":   message,
			"fields":    fields,
			"timestamp": time.Now().UTC().Format(time.RFC3339),
		}
		bodyBytes, err = json.Marshal(payload)
	}

	if err != nil {
		return err
	}
	if err := validateWebhookURL(targetURL); err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return fmt.Errorf("invalid webhook url: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "StreamForge-Alerts/1.0")

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("webhook request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		return fmt.Errorf("webhook returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(snippet)))
	}
	return nil
}

func htmlEscape(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	return r.Replace(s)
}

func validateWebhookURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return errors.New("webhook_url must be an HTTPS URL without embedded credentials")
	}
	return nil
}
