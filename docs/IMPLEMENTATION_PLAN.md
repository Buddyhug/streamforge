# Phased Implementation Plan (Antigravity Execution Checklist)

Execute phases sequentially. Mark items `[x]` only after unit/integration tests and builds pass.

## Phase 1: Core Engine & Basic Editor (MVP)
- [x] **1.1 Project Scaffolding:** Initialize Go module (`backend/`), React+Vite+TS+Tailwind app (`frontend/`), and verify `docker-compose.yml` brings up PostgreSQL 16 and Redis 7.
- [x] **1.2 Database & Security:** Apply `docs/DATABASE_SCHEMA.sql` as migration `0001_init.sql`. Implement `internal/crypto` (AES-256-GCM) with unit tests.
- [x] **1.3 Auth & Admin Bootstrap:** Implement JWT auth (`/api/v1/auth/login`) and automatic initial admin seeding from `.env`.
- [x] **1.4 Streaming M3U & XC Catalog Ingest:** Implement streaming M3U parser and XC `get_live_categories`/`get_live_streams` fetcher with batch upserts (`pgx.CopyFrom`).
- [x] **1.5 Streaming XMLTV Ingest:** Implement token-streaming XMLTV parser supporting `.xml`, `.xml.gz`, and `.zip` with batched programme inserts.
- [x] **1.6 Basic Layout Editor & Trimmed Export:** Implement Layout/Group/Channel CRUD, simple UI to add/rename/hide/reorder channels, and streaming trimmed M3U + `.xml.gz` download endpoints.
- [x] **Phase 1 Verification:** Ingest a test M3U (10k+ channels) and XMLTV, build a 20-channel layout, export trimmed M3U & `.xml.gz`, and verify only those 20 channels and their programmes exist in the output.

## Phase 2: Advanced Editing, Auto-Sync & EPG Customization
- [x] **2.1 Virtualized Channel Grid:** Build React virtualized table (`@tanstack/react-virtual` + `dnd-kit`) supporting smooth 50,000-row scrolling, multi-select, inline rename, drag-and-drop reorder, and hide/unhide.
- [x] **2.2 Bulk Operations & Duplication:** Implement bulk regex find/replace, prefix/suffix strip, case formatting, group merging, channel duplication, and auto-renumbering with dry-run diff preview.
- [x] **2.3 Auto-Syncing Categories:** Implement category linking, `include_regex`/`exclude_regex`, `layout_exclusions` tombstones, and automatic channel insertion during source syncs.
- [x] **2.4 EPG Auto-Mapper & Curated Browser:** Implement tiered auto-mapper (exact `tvg-id` → normalized → `pg_trgm` fuzzy) and Curated EPG catalog browser (`CuratedEPGClient`).
- [x] **2.5 Logo Customization & Two-Line EPG:** Implement custom logo URL/upload + local logo proxy/cache, two-line program title templates, `[LIVE]`/`[NEW]` tags, and per-channel EPG time-shift offsets.
- [x] **Phase 2 Verification:** Verify auto-sync pulls newly added mock provider channels without resurrecting excluded channels; verify generated XMLTV contains valid two-line `<title>` elements.

## Phase 3: Automation, Cloud Sync & Multi-User Management
- [x] **3.1 Background Worker & Scheduler:** Integrate `asynq` (or `river`) for scheduled source syncs, EPG syncs, and cloud sync cron jobs with `sync_jobs` audit history.
- [x] **3.2 Dropbox OAuth2 & Sync:** Implement Dropbox OAuth2 flow, token refresh, file overwrite upload, and persistent shared download link retrieval.
- [x] **3.3 Google Drive OAuth2 & Sync:** Implement Google Drive OAuth2 flow, token refresh, and file ID overwrite (`PATCH`) to preserve static download URLs.
- [x] **3.4 Multi-User & Credential Swapping:** Implement Users CRUD, `user_layouts`, and `user_source_credentials` so multiple users share one layout with distinct upstream credentials.
- [x] **Phase 3 Verification:** Verify User A and User B exported M3U files contain the same curated channel list but different upstream credentials; verify scheduled worker executes and logs job stats.

## Phase 4: Self-Hosted Xtream Codes (XC) API Server
- [x] **4.1 Core XC Endpoints:** Implement `player_api.php` (auth, `get_live_categories`, `get_live_streams`, `get_short_epg`, `get_simple_data_table`), `get.php`, and `xmltv.php`.
- [x] **4.2 Stream Routing:** Implement `/live/{u}/{p}/{stream_id}.{ext}` with HTTP `302 Redirect` mode (default) and optional reverse-proxy mode with connection limit enforcement.
- [x] **4.3 VOD & Series Passthrough:** Implement cached upstream XC proxying for `get_vod_*` and `get_series*` endpoints, respecting per-user `allowed_vod_cats` and `allowed_series_cats`, plus `/movie/...` and `/series/...` routing.
- [x] **Phase 4 Verification:** Run automated XC schema compliance tests verifying exact JSON types (`num`/`stream_id` as int, `category_id` as string, Base64 EPG fields) and test against an IPTV player (e.g., TiviMate or VLC).

## Phase 5: Advanced EPG Dummies (AEDs) & Polish
- [x] **5.1 AED Regex Parser & Synthetic Generator:** Implement `internal/aed` regex capture engine, timezone conversion, and gap-filling synthetic `<programme>` generator.
- [x] **5.2 Sports / League Matcher:** Implement pluggable `SportsDataProvider` (TheSportsDB client + Redis caching) and fuzzy team/event matching.
- [x] **5.3 AED UI Studio:** Build interactive regex tester and live XMLTV preview modal in React.
- [x] **5.4 Layout Backup/Restore & Polish:** Add JSON layout export/import, failover backup stream support, and production multi-stage Dockerfiles.
- [x] **Phase 5 Verification:** End-to-end test: sync a mock PPV channel name → run AED sports matcher → verify enriched `<programme>` appears in both trimmed XMLTV and XC `get_short_epg`.

## Phase 6: Production Delivery Hardening
- [x] **6.1 Release-safe frontend delivery:** Serve the HTML shell with no-cache headers, cache content-hashed assets immutably, and recover gracefully from stale lazy-loaded chunks after a deployment.
- [x] **Phase 6 Verification:** Validate Nginx configuration and emitted cache headers, then pass frontend typecheck/build and the complete PostgreSQL/Redis-backed backend suite.

## Phase 7: API Response Security Baseline
- [x] **7.1 Consistent response protections:** Apply backend security headers to editor, health, and XC responses, including MIME sniffing, framing, referrer, and browser capability restrictions.
- [x] **Phase 7 Verification:** Add focused middleware tests, run the complete backend suite, and pass the frontend verification/build checkpoint.

## Phase 8: Safe Runtime Observability
- [x] **8.1 Structured access visibility:** Log request method, route pattern, status, response size, duration, and request ID without recording raw paths, query strings, stream URLs, or provider credentials.
- [x] **Phase 8 Verification:** Add regression coverage proving route parameters and query secrets stay out of access logs, then pass the complete backend and frontend checkpoints.

## Phase 9: Trusted Proxy Identity
- [x] **9.1 Forwarded-header hardening:** Accept `X-Forwarded-For` and `X-Real-IP` only from configured trusted proxy networks for editor and XC authentication rate limiting.
- [x] **Phase 9 Verification:** Cover spoofed, trusted, chained, and invalid proxy headers, validate configuration loading, and pass the complete backend and frontend checkpoints.

## Phase 10: Upload Boundary Hardening
- [x] **10.1 Scoped request limits:** Apply finite multipart request ceilings, reject oversized small uploads instead of truncating them, clean temporary multipart files, and preserve 512 MB streaming M3U/XMLTV ingestion limits.
- [x] **Phase 10 Verification:** Cover request/file boundary behavior with structured 413 responses, validate the Nginx route-specific body limits, and pass the complete backend and frontend checkpoints.

## Phase 11: Browser Origin Hardening
- [x] **11.1 Fail-closed CORS defaults:** Replace the wildcard development default with explicit localhost origins, validate configured HTTP(S) origins, and preserve intentional wildcard opt-in only when explicitly configured.
- [x] **Phase 11 Verification:** Cover default, configured, invalid, and preflight origin behavior, then pass the complete backend and frontend checkpoints.

## Phase 12: SundayRoom Delivery Hardening
- [x] **12.1 Bounded destination publishing:** Give outbound SundayRoom publishes finite HTTP and acknowledgement-body limits, reject query-bearing destination URLs, and block DNS answers resolving to local, private, link-local, or unspecified addresses.
- [x] **Phase 12 Verification:** Cover private DNS rejection, acknowledgement size limits, endpoint validation, and retry behavior; keep the roadmap phase counter bounded to each phase section; then pass the complete backend and frontend checkpoints.

## Phase 13: Notification Delivery Hardening
- [x] **13.1 Guarded webhook delivery:** Require HTTPS webhook targets, bound notification HTTP calls, disable proxy bypasses, and reject DNS answers resolving to local, private, link-local, or unspecified addresses for Discord and generic webhooks.
- [x] **Phase 13 Verification:** Cover webhook URL validation and private DNS rejection, preserve Telegram and Discord integration coverage with a TLS test server, then pass the complete backend and frontend checkpoints.

## Phase 14: Logo Pack Import Hardening
- [x] **14.1 Guarded remote logo-pack fetches:** Route user-supplied logo-pack source URLs through the SSRF-safe HTTP client, reject private destinations and unsafe redirects, and reject responses larger than 10 MB instead of truncating them.
- [x] **Phase 14 Verification:** Cover private source validation and oversized remote responses, preserve the local logo-pack integration path through an explicit test-only private-network opt-in, then pass the complete backend and frontend checkpoints.

## Phase 15: Subtitle Download Hardening
- [x] **15.1 Guarded subtitle downloads:** Route subtitle provider and download requests through a DNS-aware HTTP client, reject local/private destinations and unsafe redirects, and reject oversized provider or subtitle responses instead of truncating them.
- [x] **Phase 15 Verification:** Cover private DNS answers, unsafe URLs, and oversized responses; preserve subtitle provider integration coverage through explicit test-only HTTP client injection, then pass the complete backend and frontend checkpoints.

## Phase 16: Metadata Provider Hardening
- [x] **16.1 Guarded metadata providers:** Route TMDB, OMDb, TVMaze, iTunes, and IMDb dataset requests through a DNS-aware HTTP client, reject local/private destinations and unsafe redirects, and bound metadata JSON and compressed dataset responses without changing streaming TSV ingestion.
- [x] **Phase 16 Verification:** Cover private DNS answers, unsafe URLs, unsafe redirects, and oversized metadata responses; preserve the metadata integration path through explicit test-only HTTP client injection, then pass the complete backend and frontend checkpoints.

## Phase 17: Curated EPG Source Hardening
- [x] **17.1 Guarded curated EPG fetches:** Route curated catalog and shard requests through a DNS-aware HTTP client, reject local/private destinations and unsafe redirects, and bound the catalog index response while preserving streaming XMLTV shard ingestion.
- [x] **Phase 17 Verification:** Cover private DNS answers, unsafe URLs, unsafe redirects, and oversized catalog responses; preserve the curated EPG integration path through explicit test-only HTTP client injection, then pass the complete backend and frontend checkpoints.

## Phase 18: AED Sports Provider Hardening
- [x] **18.1 Guarded sports schedule fetches:** Route TheSportsDB schedule requests through a DNS-aware HTTP client, reject local/private destinations and unsafe redirects, and bound the schedule JSON response without changing AED matching behavior.
- [x] **Phase 18 Verification:** Cover private DNS answers, unsafe URLs, unsafe redirects, oversized responses, and an injected local sports fixture, then pass the complete backend and frontend checkpoints.

## Phase 19: Cloud Sync Provider Hardening
- [x] **19.1 Guarded cloud sync calls:** Route Dropbox and Google Drive token, upload, sharing, and permission requests through a DNS-aware HTTP client, reject local/private destinations and unsafe redirects, and bound JSON responses instead of decoding unbounded provider bodies.
- [x] **Phase 19 Verification:** Cover private DNS answers, unsafe URLs, unsafe redirects, oversized responses, and both cloud integration fixtures through explicit test-only HTTP client injection, then pass the complete backend and frontend checkpoints.

## Phase 20: Curated Catalog Threads
- [x] **20.1 Source-backed movie/show threads:** Add persisted catalog threads with precreated Trakt discovery categories and a guarded ChillLink-compatible JSON feed adapter. Keep curated items separate from raw IPTV/XC provider data, encrypt feed URLs and Trakt credentials, and atomically replace items only after a successful sync.
- [x] **20.2 Catalog thread studio:** Add admin API/UI for credentials, custom threads, sync status, cached item previews, and safe deletion of non-system threads.
- [x] **20.3 Catalog playback bridge:** Cache a safe XC source catalog, match curated items by IMDb/TMDB or exact title/year, keep fuzzy matches review-only, and expose approved upstream IDs through the existing Watch Portal playback routes without storing stream URLs or credentials.
- [x] **Phase 20 Verification:** Cover Trakt and ChillLink payload normalization, source URL/credential protection, response limits, sync failure retention, catalog matching/approval, migration application, and frontend verification.
