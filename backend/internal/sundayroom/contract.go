// Package sundayroom defines the versioned boundary between StreamForge and
// the SundayRoom viewer experience. It intentionally contains no transport or
// credential logic.
package sundayroom

import "time"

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

const (
	StatusAccepted   = "accepted"
	StatusRejected   = "rejected"
	StatusSuperseded = "superseded"
)
