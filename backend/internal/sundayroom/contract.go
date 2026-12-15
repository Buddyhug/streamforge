// Package sundayroom defines the versioned boundary between StreamForge and
// the SundayRoom viewer experience. It intentionally contains no transport or
// credential logic.
package sundayroom

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const ManifestVersion = "2026-01"

type Manifest struct {
	Version     string    `json:"version"`
	Revision    string    `json:"revision"`
	PublishedAt time.Time `json:"published_at"`
	Idempotency string    `json:"idempotency_key"`
	Channels    []Channel `json:"channels"`
}

type Channel struct {
	ID       string    `json:"channel_id"`
	Name     string    `json:"name"`
	Logo     string    `json:"logo,omitempty"`
	Position int       `json:"position"`
	Programs []Program `json:"programs"`
}

type Program struct {
	ID          string    `json:"program_id"`
	Title       string    `json:"title"`
	Description string    `json:"description,omitempty"`
	StartsAt    time.Time `json:"starts_at"`
	EndsAt      time.Time `json:"ends_at"`
	PlaybackURL string    `json:"playback_url,omitempty"`
	Artwork     string    `json:"artwork,omitempty"`
	Subtitles   []string  `json:"subtitles,omitempty"`
}

type Acknowledgement struct {
	Revision    string `json:"revision"`
	Status      string `json:"status"`
	Message     string `json:"message,omitempty"`
	Idempotency string `json:"idempotency_key"`
}

func (m Manifest) Validate() error {
	if m.Version != ManifestVersion || strings.TrimSpace(m.Revision) == "" || strings.TrimSpace(m.Idempotency) == "" {
		return fmt.Errorf("manifest version, revision, or idempotency key is invalid")
	}
	if m.PublishedAt.IsZero() {
		return fmt.Errorf("manifest published_at is required")
	}
	for _, channel := range m.Channels {
		if strings.TrimSpace(channel.ID) == "" || strings.TrimSpace(channel.Name) == "" {
			return fmt.Errorf("manifest channel id and name are required")
		}
		for _, program := range channel.Programs {
			if strings.TrimSpace(program.ID) == "" || strings.TrimSpace(program.Title) == "" || !program.EndsAt.After(program.StartsAt) {
				return fmt.Errorf("manifest program id, title, and time range are required")
			}
		}
	}
	return nil
}

// RevisionFor returns a stable content revision for a lineup. The version is
// included so future contract changes cannot silently reuse old revisions.
func RevisionFor(channels []Channel) (string, error) {
	b, err := json.Marshal(channels)
	if err != nil {
		return "", fmt.Errorf("marshal lineup for revision: %w", err)
	}
	hash := sha256.Sum256(append([]byte(ManifestVersion+":"), b...))
	return "rev-" + hex.EncodeToString(hash[:8]), nil
}

func IdempotencyKey(revision string) string {
	hash := sha256.Sum256([]byte("publish:" + revision))
	return "publish-" + hex.EncodeToString(hash[:8])
}

func BuildManifest(publishedAt time.Time, channels []Channel) (Manifest, error) {
	revision, err := RevisionFor(channels)
	if err != nil {
		return Manifest{}, err
	}
	manifest := NewManifest(revision, IdempotencyKey(revision), publishedAt, channels)
	if err := manifest.Validate(); err != nil {
		return Manifest{}, err
	}
	return manifest, nil
}

const (
	StatusAccepted   = "accepted"
	StatusRejected   = "rejected"
	StatusSuperseded = "superseded"
)
