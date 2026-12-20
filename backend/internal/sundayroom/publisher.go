package sundayroom

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const maxAcknowledgementBodyBytes = 1 << 20

type Publisher struct {
	Client  *http.Client
	BaseURL string
}

func (p Publisher) Publish(ctx context.Context, manifest Manifest, credential string) (Acknowledgement, error) {
	if err := ValidateEndpoint(p.BaseURL); err != nil {
		return Acknowledgement{}, err
	}
	if err := manifest.Validate(); err != nil {
		return Acknowledgement{}, err
	}
	body, err := json.Marshal(manifest)
	if err != nil {
		return Acknowledgement{}, fmt.Errorf("marshal manifest: %w", err)
	}
	client := p.Client
	if client == nil {
		client = newPublisherHTTPClient()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(p.BaseURL, "/")+"/manifest", bytes.NewReader(body))
	if err != nil {
		return Acknowledgement{}, fmt.Errorf("create publish request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-StreamForge-Manifest-Version", manifest.Version)
	req.Header.Set("Idempotency-Key", manifest.Idempotency)
	if credential != "" {
		req.Header.Set("Authorization", "Bearer "+credential)
	}
	res, err := client.Do(req)
	if err != nil {
		return Acknowledgement{}, fmt.Errorf("publish manifest: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode < http.StatusOK || res.StatusCode >= http.StatusMultipleChoices {
		return Acknowledgement{}, fmt.Errorf("publish manifest: destination returned %s", res.Status)
	}
	ackBody, err := io.ReadAll(io.LimitReader(res.Body, maxAcknowledgementBodyBytes+1))
	if err != nil {
		return Acknowledgement{}, fmt.Errorf("read acknowledgement: %w", err)
	}
	if len(ackBody) > maxAcknowledgementBodyBytes {
		return Acknowledgement{}, fmt.Errorf("acknowledgement exceeds %d-byte limit", maxAcknowledgementBodyBytes)
	}
	var ack Acknowledgement
	if err := json.Unmarshal(ackBody, &ack); err != nil {
		return Acknowledgement{}, fmt.Errorf("decode acknowledgement: %w", err)
	}
	if ack.Revision != manifest.Revision || ack.Idempotency != manifest.Idempotency {
		return Acknowledgement{}, fmt.Errorf("acknowledgement does not match published manifest")
	}
	if ack.Status != StatusAccepted && ack.Status != StatusRejected && ack.Status != StatusSuperseded {
		return Acknowledgement{}, fmt.Errorf("unknown acknowledgement status %q", ack.Status)
	}
	return ack, nil
}

// PublishWithRetry retries a publish with the same idempotency key. The
// caller controls the bounded attempt count and delay so workers can apply
// their own scheduling policy without hiding retries inside the HTTP client.
func (p Publisher) PublishWithRetry(ctx context.Context, manifest Manifest, credential string, attempts int, delay time.Duration) (Acknowledgement, error) {
	if attempts < 1 {
		return Acknowledgement{}, fmt.Errorf("retry attempts must be at least one")
	}
	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		ack, err := p.Publish(ctx, manifest, credential)
		if err == nil {
			return ack, nil
		}
		lastErr = err
		if attempt == attempts-1 {
			break
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return Acknowledgement{}, ctx.Err()
		case <-timer.C:
		}
	}
	return Acknowledgement{}, fmt.Errorf("publish failed after %d attempts: %w", attempts, lastErr)
}

func NewManifest(revision, idempotency string, publishedAt time.Time, channels []Channel) Manifest {
	return Manifest{Version: ManifestVersion, Revision: revision, PublishedAt: publishedAt, Idempotency: idempotency, Channels: channels}
}
