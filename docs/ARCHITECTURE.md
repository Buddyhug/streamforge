# System Architecture

## 1. High-Level Overview

```text
                       ┌──────────────────────────────────────┐
                       │      React + TypeScript Web UI       │
                       │  (TanStack Virtual Grid, dnd-kit)    │
                       └──────────────────┬───────────────────┘
                                          │ REST / JSON
                                          ▼
┌─────────────────────────────────────────────────────────────────────────────┐
│                           Go Backend Server                                 │
│  ┌──────────────┐  ┌──────────────┐  ┌──────────────┐  ┌─────────────────┐  │
│  │  Editor API  │  │  XC API Srv  │  │  Export Svc  │  │  Worker Engine  │  │
│  │  /api/v1/*   │  │ player_api   │  │ M3U / XMLTV  │  │ Cron + Asynq    │  │
│  └──────┬───────┘  └──────┬───────┘  └──────┬───────┘  └────────┬────────┘  │
│         │                 │                 │                   │           │
│         └─────────────────┴─────────────────┴───────────────────┘           │
│                                     │                                       │
│   ┌──────────────┐  ┌───────────────┴──────────────┐  ┌─────────────────┐   │
│   │  M3U/XMLTV   │  │    AED & Sports Matcher      │  │  Cloud Sync     │   │
│   │  Streamers   │  │  (Regex + Sports APIs)       │  │ Dropbox / GDrive│   │
│   └──────────────┘  └──────────────────────────────┘  └─────────────────┘   │
└───────────────────┬───────────────────────────────────────┬─────────────────┘
                    │                                       │
                    ▼                                       ▼
        ┌───────────────────────┐               ┌───────────────────────┐
        │     PostgreSQL 16     │               │        Redis 7        │
        │ (pg_trgm, JSONB, DDL) │               │ (Jobs, XC Cache, Lim) │
        └───────────────────────┘               └───────────────────────┘
```

## 2. Monorepo Directory Structure

```text
streamforge/
├── backend/
│   ├── cmd/
│   │   └── server/
│   │       └── main.go              # Entrypoint: HTTP server + Worker runner
│   ├── internal/
│   │   ├── api/                     # Editor REST handlers & middleware (JWT auth)
│   │   ├── config/                  # Env config loading & validation
│   │   ├── crypto/                  # AES-256-GCM encryption for secrets & OAuth tokens
│   │   ├── db/                      # pgxpool, migrations, SQL queries
│   │   ├── ingest/                  # Streaming M3U, XC catalog, & XMLTV parsers
│   │   ├── layout/                  # Layout CRUD, bulk transforms, auto-sync diffing
│   │   ├── epg/                     # Auto-mapper, curated EPG client, 2-line formatter
│   │   ├── aed/                     # Regex event parser, sports API client, synthetic EPG
│   │   ├── export/                  # Streaming trimmed M3U & .xml.gz writers
│   │   ├── cloud/                   # Dropbox & Google Drive OAuth2 + uploaders
│   │   ├── xc/                      # Xtream Codes API server + 302/proxy router
│   │   └── worker/                  # Scheduled sync jobs & retry orchestration
│   ├── migrations/                  # Numbered SQL migration files
│   ├── Dockerfile
│   └── go.mod
├── frontend/
│   ├── src/
│   │   ├── api/                     # Typed API client & React Query hooks
│   │   ├── components/
│   │   │   ├── grid/                # Virtualized channel grid & drag-drop handlers
│   │   │   ├── bulk/                # Bulk regex/formatting modal with diff preview
│   │   │   ├── epg/                 # EPG mapper, 2-line preview, curated browser
│   │   │   ├── aed/                 # AED regex tester & sports league configurator
│   │   │   └── users/               # Multi-user & XC credential management
│   │   ├── pages/                   # Sources, Layouts, EPGs, AEDs, Cloud Sync, Users
│   │   └── types/                   # Shared TypeScript interfaces
│   ├── Dockerfile
│   └── package.json
├── docker-compose.yml
└── .env.example
```

## 3. Critical Data Pipelines

### Pipeline 1: Source Ingestion & Auto-Sync
1. Worker fetches upstream M3U (HTTP stream) or XC `get_live_categories` + `get_live_streams`.
2. Streaming parser extracts `tvg-id`, `tvg-name`, `tvg-logo`, `group-title`, catchup attributes, and stream URL.
3. Upsert into `provider_categories` and `provider_channels` using stable key `(source_id, external_id)` where `external_id` is XC `stream_id` or a SHA-256 hash of normalized stream path/name.
4. Channels absent from the new snapshot are flagged `is_active = false`.
5. For every `layout_group` with `auto_sync = true` linked to an updated `provider_category`:
   - Find newly active `provider_channels` not already in `layout_channels` and not in `layout_exclusions`.
   - Apply group's `include_regex` / `exclude_regex`.
   - Insert into `layout_channels`, run group's default formatting rules, assign next channel number, and run EPG auto-mapper.

### Pipeline 2: Trimmed Export & Cloud Sync
1. Resolve layout + target user (injecting user's assigned upstream credentials if credential-swapping is configured).
2. Stream enabled `layout_channels` ordered by `(group.sort_order, channel.sort_order)` to `output.m3u8`.
3. Collect distinct `effective_epg_id` values from visible channels.
4. Stream `<channel>` tags and time-windowed `<programme>` tags from `epg_programmes` (plus AED-generated programmes) through the EPG formatter (2-line titles, time offsets, custom tags) directly into a `gzip.Writer` → `guide.xml.gz`.
5. If Cloud Sync target is configured, upload via Dropbox `/files/upload` (overwrite mode) or Google Drive `PATCH /upload/drive/v3/files/{fileId}` (updating existing file ID so shared download links never break).

### Pipeline 3: Xtream Codes (XC) Request Flow
1. Client sends `GET /player_api.php?username=U&password=P&action=...`
2. Authenticate `(U, P)` against `users` table (bcrypt/argon2 hash or indexed XC token).
3. Live TV actions (`get_live_categories`, `get_live_streams`, `get_short_epg`): served directly from the user's assigned `layout_groups`, `layout_channels`, and `epg_programmes` (cached in Redis for 60s).
4. VOD & Series actions (`get_vod_categories`, `get_vod_streams`, `get_series*`): proxied/cached from the user's upstream XC source(s), filtered by admin-configured allowed VOD/Series category IDs.
5. Stream Playback (`GET /live/{u}/{p}/{stream_id}.{ext}`):
   - Resolve `stream_id` → `layout_channel` → `provider_channel` URL with user's upstream credentials.
   - Default mode: return HTTP `302 Found` with `Location: <upstream_url>`.
   - Proxy mode (optional): reverse-proxy the stream body with connection tracking.
