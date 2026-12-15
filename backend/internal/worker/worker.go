package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/robfig/cron/v3"
	"github.com/streamforge/backend/internal/cloud"
	"github.com/streamforge/backend/internal/crypto"
	"github.com/streamforge/backend/internal/epg"
	"github.com/streamforge/backend/internal/ingest"
	"github.com/streamforge/backend/internal/layout"
)

const (
	TaskSourceSync = "streamforge:source_sync"
	TaskEPGSync    = "streamforge:epg_sync"
	TaskCloudPush  = "streamforge:cloud_push"
)

type jobPayload struct {
	JobID    uuid.UUID `json:"job_id"`
	TargetID uuid.UUID `json:"target_id"`
}

// SyncJobDTO is the audit log record stored in sync_jobs.
type SyncJobDTO struct {
	ID           uuid.UUID       `json:"id"`
	JobType      string          `json:"job_type"`
	TargetID     uuid.UUID       `json:"target_id"`
	Status       string          `json:"status"`
	Stats        json.RawMessage `json:"stats"`
	ErrorMessage *string         `json:"error_message"`
	StartedAt    *time.Time      `json:"started_at"`
	FinishedAt   *time.Time      `json:"finished_at"`
	CreatedAt    time.Time       `json:"created_at"`
}

// Engine manages the Asynq Redis job queue, worker server, cron scheduler, and sync_jobs audit log.
type Engine struct {
	pool      *pgxpool.Pool
	cipher    *crypto.Cipher
	ingestSvc *ingest.Service
	epgSvc    *epg.Service
	layoutSvc *layout.Service
	cloudSvc  *cloud.Service
	client    *asynq.Client
	server    *asynq.Server
	mux       *asynq.ServeMux
}

// NewEngine initializes the Asynq Redis client and worker server.
func NewEngine(
	redisURL string,
	pool *pgxpool.Pool,
	cipher *crypto.Cipher,
	ingestSvc *ingest.Service,
	epgSvc *epg.Service,
	layoutSvc *layout.Service,
	cloudSvc *cloud.Service,
) (*Engine, error) {
	opt, err := asynq.ParseRedisURI(redisURL)
	if err != nil {
		return nil, fmt.Errorf("parsing REDIS_URL: %w", err)
	}

	e := &Engine{
		pool:      pool,
		cipher:    cipher,
		ingestSvc: ingestSvc,
		epgSvc:    epgSvc,
		layoutSvc: layoutSvc,
		cloudSvc:  cloudSvc,
		client:    asynq.NewClient(opt),
		server: asynq.NewServer(opt, asynq.Config{
			Concurrency: 4,
			Queues: map[string]int{
				"default": 5,
			},
		}),
		mux: asynq.NewServeMux(),
	}

	e.mux.HandleFunc(TaskSourceSync, e.handleSourceSyncTask)
	e.mux.HandleFunc(TaskEPGSync, e.handleEPGSyncTask)
	e.mux.HandleFunc(TaskCloudPush, e.handleCloudPushTask)
	return e, nil
}

// Start begins processing background Asynq tasks and starts the minute-level cron scheduler.
func (e *Engine) Start(ctx context.Context) error {
	if err := e.server.Start(e.mux); err != nil {
		return fmt.Errorf("starting asynq worker: %w", err)
	}
	go e.runSchedulerLoop(ctx)
	slog.Info("background worker & cron scheduler started")
	return nil
}

// Shutdown gracefully drains running jobs and closes Redis connections.
func (e *Engine) Shutdown() {
	e.server.Shutdown()
	_ = e.client.Close()
}

func (e *Engine) recordQueuedJob(ctx context.Context, jobType string, targetID uuid.UUID) (uuid.UUID, error) {
	var jobID uuid.UUID
	err := e.pool.QueryRow(ctx, `
		INSERT INTO sync_jobs (job_type, target_id, status)
		VALUES ($1, $2, 'queued')
		RETURNING id
	`, jobType, targetID).Scan(&jobID)
	return jobID, err
}

func (e *Engine) markJobRunning(ctx context.Context, jobID uuid.UUID) {
	_, _ = e.pool.Exec(ctx, `
		UPDATE sync_jobs SET status = 'running', started_at = NOW() WHERE id = $1
	`, jobID)
}

func (e *Engine) markJobCompleted(ctx context.Context, jobID uuid.UUID, stats any) {
	raw, _ := json.Marshal(stats)
	if len(raw) == 0 {
		raw = []byte("{}")
	}
	_, _ = e.pool.Exec(ctx, `
		UPDATE sync_jobs
		SET status = 'completed', stats = $2::jsonb, finished_at = NOW(), error_message = NULL
		WHERE id = $1
	`, jobID, string(raw))
}

func (e *Engine) markJobFailed(ctx context.Context, jobID uuid.UUID, err error) {
	msg := err.Error()
	_, _ = e.pool.Exec(ctx, `
		UPDATE sync_jobs
		SET status = 'failed', error_message = $2, finished_at = NOW()
		WHERE id = $1
	`, jobID, msg)
}

// EnqueueSourceSync records a sync_jobs entry and enqueues a background source sync task.
func (e *Engine) EnqueueSourceSync(ctx context.Context, sourceID uuid.UUID) (uuid.UUID, error) {
	jobID, err := e.recordQueuedJob(ctx, "source_sync", sourceID)
	if err != nil {
		return uuid.Nil, err
	}
	raw, _ := json.Marshal(jobPayload{JobID: jobID, TargetID: sourceID})
	if _, err := e.client.EnqueueContext(ctx, asynq.NewTask(TaskSourceSync, raw), asynq.MaxRetry(2)); err != nil {
		e.markJobFailed(ctx, jobID, err)
		return jobID, err
	}
	return jobID, nil
}

// EnqueueEPGSync records a sync_jobs entry and enqueues a background EPG sync task.
func (e *Engine) EnqueueEPGSync(ctx context.Context, epgSourceID uuid.UUID) (uuid.UUID, error) {
	jobID, err := e.recordQueuedJob(ctx, "epg_sync", epgSourceID)
	if err != nil {
		return uuid.Nil, err
	}
	raw, _ := json.Marshal(jobPayload{JobID: jobID, TargetID: epgSourceID})
	if _, err := e.client.EnqueueContext(ctx, asynq.NewTask(TaskEPGSync, raw), asynq.MaxRetry(2)); err != nil {
		e.markJobFailed(ctx, jobID, err)
		return jobID, err
	}
	return jobID, nil
}

// EnqueueCloudPush records a sync_jobs entry and enqueues a background cloud sync upload task.
func (e *Engine) EnqueueCloudPush(ctx context.Context, targetID uuid.UUID) (uuid.UUID, error) {
	jobID, err := e.recordQueuedJob(ctx, "cloud_push", targetID)
	if err != nil {
		return uuid.Nil, err
	}
	raw, _ := json.Marshal(jobPayload{JobID: jobID, TargetID: targetID})
	if _, err := e.client.EnqueueContext(ctx, asynq.NewTask(TaskCloudPush, raw), asynq.MaxRetry(2)); err != nil {
		e.markJobFailed(ctx, jobID, err)
		return jobID, err
	}
	return jobID, nil
}

func (e *Engine) handleSourceSyncTask(ctx context.Context, t *asynq.Task) error {
	var p jobPayload
	if err := json.Unmarshal(t.Payload(), &p); err != nil {
		return err
	}
	e.markJobRunning(ctx, p.JobID)

	stats, err := e.ingestSvc.SyncSource(ctx, p.TargetID)
	if err != nil {
		e.markJobFailed(ctx, p.JobID, err)
		return err
	}
	autoStats, _ := e.layoutSvc.RunAutoSyncForSource(ctx, p.TargetID)
	e.markJobCompleted(ctx, p.JobID, map[string]any{
		"ingest":    stats,
		"auto_sync": autoStats,
	})
	return nil
}

func (e *Engine) handleEPGSyncTask(ctx context.Context, t *asynq.Task) error {
	var p jobPayload
	if err := json.Unmarshal(t.Payload(), &p); err != nil {
		return err
	}
	e.markJobRunning(ctx, p.JobID)

	var epgType string
	var urlEnc, keyEnc []byte
	if err := e.pool.QueryRow(ctx, `SELECT epg_type, url_enc, api_key_enc FROM epg_sources WHERE id = $1`, p.TargetID).Scan(&epgType, &urlEnc, &keyEnc); err != nil {
		e.markJobFailed(ctx, p.JobID, err)
		return err
	}

	if epgType == "curated_api" {
		baseURL, _ := e.cipher.DecryptString(urlEnc)
		apiKey := ""
		if len(keyEnc) > 0 {
			apiKey, _ = e.cipher.DecryptString(keyEnc)
		}
		stats, err := e.epgSvc.SyncCuratedSource(ctx, p.TargetID, baseURL, apiKey)
		if err != nil {
			e.markJobFailed(ctx, p.JobID, err)
			return err
		}
		e.markJobCompleted(ctx, p.JobID, stats)
		return nil
	}

	stats, err := e.ingestSvc.SyncEPGSource(ctx, p.TargetID)
	if err != nil {
		e.markJobFailed(ctx, p.JobID, err)
		return err
	}
	e.markJobCompleted(ctx, p.JobID, stats)
	return nil
}

func (e *Engine) handleCloudPushTask(ctx context.Context, t *asynq.Task) error {
	var p jobPayload
	if err := json.Unmarshal(t.Payload(), &p); err != nil {
		return err
	}
	e.markJobRunning(ctx, p.JobID)

	stats, err := e.cloudSvc.ExecuteTarget(ctx, p.TargetID)
	if err != nil {
		e.markJobFailed(ctx, p.JobID, err)
		return err
	}
	e.markJobCompleted(ctx, p.JobID, stats)
	return nil
}

// ListJobs returns recent sync_jobs audit records ordered newest-first.
func (e *Engine) ListJobs(ctx context.Context, limit int) ([]SyncJobDTO, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := e.pool.Query(ctx, `
		SELECT id, job_type, target_id, status, COALESCE(stats, '{}'::jsonb), error_message, started_at, finished_at, created_at
		FROM sync_jobs
		ORDER BY created_at DESC
		LIMIT $1
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]SyncJobDTO, 0)
	for rows.Next() {
		var item SyncJobDTO
		if err := rows.Scan(
			&item.ID, &item.JobType, &item.TargetID, &item.Status,
			&item.Stats, &item.ErrorMessage, &item.StartedAt, &item.FinishedAt, &item.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// runSchedulerLoop wakes once per minute to enqueue due source syncs and cron cloud sync targets.
func (e *Engine) runSchedulerLoop(ctx context.Context) {
	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			e.scheduleDueSources(ctx, now.UTC())
			e.scheduleDueCloudTargets(ctx, now.UTC())
		}
	}
}

func (e *Engine) scheduleDueSources(ctx context.Context, now time.Time) {
	rows, err := e.pool.Query(ctx, `
		SELECT id
		FROM sources
		WHERE sync_interval_mins > 0
		  AND source_type IN ('m3u_url', 'xc_api')
		  AND (last_synced_at IS NULL OR last_synced_at <= $1 - (sync_interval_mins || ' minutes')::interval)
	`, now)
	if err != nil {
		return
	}
	defer rows.Close()

	for rows.Next() {
		var sid uuid.UUID
		if err := rows.Scan(&sid); err == nil {
			_, _ = e.EnqueueSourceSync(ctx, sid)
		}
	}
}

func (e *Engine) scheduleDueCloudTargets(ctx context.Context, now time.Time) {
	rows, err := e.pool.Query(ctx, `
		SELECT id, cron_schedule, last_synced_at
		FROM cloud_sync_targets
		WHERE is_enabled = TRUE
	`)
	if err != nil {
		return
	}
	defer rows.Close()

	parser := cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)
	windowStart := now.Truncate(time.Minute).Add(-time.Second)

	for rows.Next() {
		var tid uuid.UUID
		var expr string
		var lastSynced *time.Time
		if err := rows.Scan(&tid, &expr, &lastSynced); err != nil {
			continue
		}
		sched, err := parser.Parse(expr)
		if err != nil {
			continue
		}
		nextTick := sched.Next(windowStart)
		if !nextTick.After(now) {
			if lastSynced != nil && now.Sub(*lastSynced) < 50*time.Second {
				continue
			}
			_, _ = e.EnqueueCloudPush(ctx, tid)
		}
	}
}
