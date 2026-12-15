package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/robfig/cron/v3"
	"github.com/streamforge/backend/internal/aed"
	"github.com/streamforge/backend/internal/cloud"
	"github.com/streamforge/backend/internal/crypto"
	"github.com/streamforge/backend/internal/epg"
	"github.com/streamforge/backend/internal/ingest"
	"github.com/streamforge/backend/internal/layout"
)

const (
	TaskSourceSync = "streamforge:source_sync"
	TaskEPGSync    = "streamforge:epg_sync"
	TaskAEDRun     = "streamforge:aed_run"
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

// Notifier dispatches background job alerts to Discord, Telegram, or generic webhooks.
type Notifier interface {
	Dispatch(ctx context.Context, event, title, message string, fields map[string]string)
}

// Engine manages the Asynq Redis job queue, worker server, cron scheduler, and sync_jobs audit log.
type Engine struct {
	pool                *pgxpool.Pool
	cipher              *crypto.Cipher
	ingestSvc           *ingest.Service
	epgSvc              *epg.Service
	aedSvc              *aed.Service
	layoutSvc           *layout.Service
	cloudSvc            *cloud.Service
	notifier            Notifier
	epgSyncIntervalMins int
	aedSyncIntervalMins int
	lastEPGPrune        time.Time
	client              *asynq.Client
	server              *asynq.Server
	mux                 *asynq.ServeMux
}

// SetNotifier attaches an optional notification dispatcher for job completion/failure alerts.
func (e *Engine) SetNotifier(n Notifier) {
	e.notifier = n
}

// NewEngine initializes the Asynq Redis client and worker server.
func NewEngine(
	redisURL string,
	pool *pgxpool.Pool,
	cipher *crypto.Cipher,
	ingestSvc *ingest.Service,
	epgSvc *epg.Service,
	aedSvc *aed.Service,
	layoutSvc *layout.Service,
	cloudSvc *cloud.Service,
	epgSyncIntervalMins int,
	aedSyncIntervalMins int,
) (*Engine, error) {
	opt, err := asynq.ParseRedisURI(redisURL)
	if err != nil {
		return nil, fmt.Errorf("parsing REDIS_URL: %w", err)
	}

	e := &Engine{
		pool:                pool,
		cipher:              cipher,
		ingestSvc:           ingestSvc,
		epgSvc:              epgSvc,
		aedSvc:              aedSvc,
		layoutSvc:           layoutSvc,
		cloudSvc:            cloudSvc,
		epgSyncIntervalMins: epgSyncIntervalMins,
		aedSyncIntervalMins: aedSyncIntervalMins,
		client:              asynq.NewClient(opt),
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
	e.mux.HandleFunc(TaskAEDRun, e.handleAEDRunTask)
	e.mux.HandleFunc(TaskCloudPush, e.handleCloudPushTask)
	return e, nil
}

// Start begins processing background Asynq tasks and starts the minute-level cron scheduler.
func (e *Engine) Start(ctx context.Context) error {
	if err := e.server.Start(e.mux); err != nil {
		return fmt.Errorf("starting asynq worker: %w", err)
	}
	go e.runSchedulerLoop(ctx)
	slog.Info("background worker & auto-update scheduler started",
		"epg_interval_mins", e.epgSyncIntervalMins,
		"aed_interval_mins", e.aedSyncIntervalMins,
	)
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
	var jobType string
	_ = e.pool.QueryRow(ctx, `
		UPDATE sync_jobs
		SET status = 'completed', stats = $2::jsonb, finished_at = NOW(), error_message = NULL
		WHERE id = $1
		RETURNING job_type
	`, jobID, string(raw)).Scan(&jobType)

	if e.notifier != nil && jobType != "" {
		event := "sync_completed"
		title := "StreamForge Sync Completed"
		if jobType == "cloud_push" {
			event = "cloud_pushed"
			title = "StreamForge Cloud Sync Published"
		}
		e.notifier.Dispatch(ctx, event, title, fmt.Sprintf("Background job `%s` completed successfully.", jobType), map[string]string{
			"Job Type": jobType,
			"Job ID":   jobID.String()[:8],
		})
	}
}

func (e *Engine) markJobFailed(ctx context.Context, jobID uuid.UUID, err error) {
	msg := err.Error()
	var jobType string
	_ = e.pool.QueryRow(ctx, `
		UPDATE sync_jobs
		SET status = 'failed', error_message = $2, finished_at = NOW()
		WHERE id = $1
		RETURNING job_type
	`, jobID, msg).Scan(&jobType)

	if e.notifier != nil && jobType != "" {
		e.notifier.Dispatch(ctx, "sync_failed", "StreamForge Background Job Failed", msg, map[string]string{
			"Job Type": jobType,
			"Job ID":   jobID.String()[:8],
		})
	}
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

// EnqueueAEDRun records a sync_jobs entry and enqueues synthetic AED EPG regeneration for a layout.
func (e *Engine) EnqueueAEDRun(ctx context.Context, layoutID uuid.UUID) (uuid.UUID, error) {
	jobID, err := e.recordQueuedJob(ctx, "aed_run", layoutID)
	if err != nil {
		return uuid.Nil, err
	}
	raw, _ := json.Marshal(jobPayload{JobID: jobID, TargetID: layoutID})
	if _, err := e.client.EnqueueContext(ctx, asynq.NewTask(TaskAEDRun, raw), asynq.MaxRetry(2)); err != nil {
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

	// Automatically regenerate AED EPGs for any layout using channels from this refreshed source
	// (so updated live PPV/sports channel names immediately refresh their guide data).
	aedLayoutsRefreshed := 0
	if e.aedSvc != nil {
		rows, err := e.pool.Query(ctx, `
			SELECT DISTINCT lc.layout_id
			FROM layout_channels lc
			JOIN provider_channels pc ON pc.id = lc.provider_channel_id
			WHERE pc.source_id = $1 AND lc.aed_profile_id IS NOT NULL
		`, p.TargetID)
		if err == nil {
			var layoutIDs []uuid.UUID
			for rows.Next() {
				var lid uuid.UUID
				if rows.Scan(&lid) == nil {
					layoutIDs = append(layoutIDs, lid)
				}
			}
			rows.Close()
			for _, lid := range layoutIDs {
				if _, err := e.aedSvc.SyncLayoutAEDs(ctx, lid); err == nil {
					aedLayoutsRefreshed++
				}
			}
		}
	}

	e.markJobCompleted(ctx, p.JobID, map[string]any{
		"ingest":                stats,
		"auto_sync":             autoStats,
		"aed_layouts_refreshed": aedLayoutsRefreshed,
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

func (e *Engine) handleAEDRunTask(ctx context.Context, t *asynq.Task) error {
	var p jobPayload
	if err := json.Unmarshal(t.Payload(), &p); err != nil {
		return err
	}
	e.markJobRunning(ctx, p.JobID)
	if e.aedSvc == nil {
		err := fmt.Errorf("aed service not configured")
		e.markJobFailed(ctx, p.JobID, err)
		return err
	}
	stats, err := e.aedSvc.SyncLayoutAEDs(ctx, p.TargetID)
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
	if e.cloudSvc == nil {
		err := fmt.Errorf("cloud service not configured")
		e.markJobFailed(ctx, p.JobID, err)
		return err
	}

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

// RunScheduledTick evaluates all due sources, EPG sources, AED layouts, and cron cloud targets.
func (e *Engine) RunScheduledTick(ctx context.Context, now time.Time) {
	now = now.UTC()
	e.scheduleDueSources(ctx, now)
	e.scheduleDueEPGSources(ctx, now)
	e.scheduleDueAEDLayouts(ctx, now)
	e.scheduleDueCloudTargets(ctx, now)
	e.pruneExpiredEPGIfDue(ctx, now)
}

// pruneExpiredEPGIfDue deletes stale non-AED programmes older than 3 days once every 6 hours
// to keep epg_programmes compact and queries fast.
func (e *Engine) pruneExpiredEPGIfDue(ctx context.Context, now time.Time) {
	if !e.lastEPGPrune.IsZero() && now.Sub(e.lastEPGPrune) < 6*time.Hour {
		return
	}
	e.lastEPGPrune = now
	cutoff := now.AddDate(0, 0, -3)
	tag, err := e.pool.Exec(ctx, `
		DELETE FROM epg_programmes
		WHERE stop_time < $1 AND is_aed_generated = FALSE
	`, cutoff)
	if err != nil {
		slog.Warn("pruneExpiredEPGIfDue failed", "error", err)
		return
	}
	if tag.RowsAffected() > 0 {
		slog.Info("pruned expired epg programmes", "rows_deleted", tag.RowsAffected())
	}
}

// runSchedulerLoop wakes once per minute to enqueue due source, EPG, AED, and cloud sync jobs.
func (e *Engine) runSchedulerLoop(ctx context.Context) {
	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			e.RunScheduledTick(ctx, now.UTC())
		}
	}
}

func (e *Engine) hasRecentActiveJob(ctx context.Context, jobType string, targetID uuid.UUID) bool {
	var exists bool
	_ = e.pool.QueryRow(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM sync_jobs
			WHERE job_type = $1
			  AND target_id = $2
			  AND status IN ('queued', 'running')
			  AND created_at > NOW() - INTERVAL '30 minutes'
		)
	`, jobType, targetID).Scan(&exists)
	return exists
}

func (e *Engine) scheduleDueSources(ctx context.Context, now time.Time) {
	rows, err := e.pool.Query(ctx, `
		SELECT id
		FROM sources
		WHERE sync_interval_mins > 0
		  AND source_type IN ('m3u_url', 'xc_api')
		  AND (last_synced_at IS NULL OR last_synced_at <= $1::timestamptz - (sync_interval_mins * INTERVAL '1 minute'))
	`, now)
	if err != nil {
		slog.Warn("scheduleDueSources query failed", "error", err)
		return
	}
	defer rows.Close()

	for rows.Next() {
		var sid uuid.UUID
		if err := rows.Scan(&sid); err == nil {
			if !e.hasRecentActiveJob(ctx, "source_sync", sid) {
				_, _ = e.EnqueueSourceSync(ctx, sid)
			}
		}
	}
}

func (e *Engine) scheduleDueEPGSources(ctx context.Context, now time.Time) {
	if e.epgSyncIntervalMins <= 0 {
		return
	}
	cutoff := now.Add(-time.Duration(e.epgSyncIntervalMins) * time.Minute)
	rows, err := e.pool.Query(ctx, `
		SELECT id, url_enc
		FROM epg_sources
		WHERE is_enabled = TRUE
		  AND (last_synced_at IS NULL OR last_synced_at <= $1)
	`, cutoff)
	if err != nil {
		slog.Warn("scheduleDueEPGSources query failed", "error", err)
		return
	}
	defer rows.Close()

	for rows.Next() {
		var eid uuid.UUID
		var urlEnc []byte
		if err := rows.Scan(&eid, &urlEnc); err != nil {
			continue
		}
		// Only auto-refresh remote HTTP(S) EPG URLs (skip static one-off uploaded local files).
		if rawURL, err := e.cipher.DecryptString(urlEnc); err == nil {
			if !strings.HasPrefix(rawURL, "http://") && !strings.HasPrefix(rawURL, "https://") {
				continue
			}
		}
		if !e.hasRecentActiveJob(ctx, "epg_sync", eid) {
			_, _ = e.EnqueueEPGSync(ctx, eid)
		}
	}
}

func (e *Engine) scheduleDueAEDLayouts(ctx context.Context, now time.Time) {
	if e.aedSyncIntervalMins <= 0 || e.aedSvc == nil {
		return
	}
	cutoff := now.Add(-time.Duration(e.aedSyncIntervalMins) * time.Minute)
	rows, err := e.pool.Query(ctx, `
		SELECT DISTINCT lc.layout_id
		FROM layout_channels lc
		WHERE lc.aed_profile_id IS NOT NULL
		  AND NOT EXISTS (
			  SELECT 1 FROM sync_jobs sj
			  WHERE sj.job_type = 'aed_run'
			    AND sj.target_id = lc.layout_id
			    AND sj.created_at > $1
		  )
	`, cutoff)
	if err != nil {
		slog.Warn("scheduleDueAEDLayouts query failed", "error", err)
		return
	}
	defer rows.Close()

	for rows.Next() {
		var lid uuid.UUID
		if err := rows.Scan(&lid); err == nil {
			if !e.hasRecentActiveJob(ctx, "aed_run", lid) {
				_, _ = e.EnqueueAEDRun(ctx, lid)
			}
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
			if !e.hasRecentActiveJob(ctx, "cloud_push", tid) {
				_, _ = e.EnqueueCloudPush(ctx, tid)
			}
		}
	}
}
