package sundayroom

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

type Publisher struct {
	Client  *http.Client
	BaseURL string
}

func (p Publisher) Publish(ctx context.Context, manifest Manifest, credential string) (Acknowledgement, error) {
	if err := ValidateEndpoint(p.BaseURL); err != nil {
		return Acknowledgement{}, err
	}
	if manifest.Version == "" || manifest.Revision == "" || manifest.Idempotency == "" {
		return Acknowledgement{}, fmt.Errorf("manifest version, revision, and idempotency key are required")
	}
	body, err := json.Marshal(manifest)
	if err != nil {
		return Acknowledgement{}, fmt.Errorf("marshal manifest: %w", err)
	}
	client := p.Client
	if client == nil {
		client = http.DefaultClient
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
	var ack Acknowledgement
	if err := json.NewDecoder(res.Body).Decode(&ack); err != nil {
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

func NewManifest(revision, idempotency string, publishedAt time.Time, channels []Channel) Manifest {
	return Manifest{Version: ManifestVersion, Revision: revision, PublishedAt: publishedAt, Idempotency: idempotency, Channels: channels}
}
