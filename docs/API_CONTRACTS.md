# API Contracts

## Operational probes

- `GET /healthz` → Lightweight liveness check backed by PostgreSQL; returns `200` while the process and database are reachable.
- `GET /readyz` → Dependency readiness check for PostgreSQL and Redis. Returns `200` with `{"status":"ready","dependencies":{"database":"ok","redis":"ok"}}` when both are reachable, otherwise `503` with the unavailable dependency identified.

## 1. Editor REST API (`/api/v1`)

All endpoints (except `/api/v1/auth/login`) require `Authorization: Bearer <JWT>`.

### Sources
- `GET /api/v1/sources` — List all IPTV sources and sync statuses.
- `POST /api/v1/sources` — Create M3U or XC source.
- `POST /api/v1/sources/:id/sync` — Trigger async ingestion & auto-sync job.
- `GET /api/v1/sources/:id/categories` — List provider categories.
- `GET /api/v1/sources/:id/channels?q=&category_id=&page=&limit=` — Search raw provider channels.

### Layouts, Groups & Channels
- `GET /api/v1/layouts` / `POST /api/v1/layouts` — Manage layouts.
- `POST /api/v1/layouts/:id/clone` — Clone layout.
- `GET /api/v1/layouts/:id/groups` / `POST /api/v1/layouts/:id/groups` — Manage groups.
- `PATCH /api/v1/layouts/:id/groups/reorder` — Batch update group `sort_order`.
- `POST /api/v1/layouts/:id/groups/merge` — Merge multiple groups into one target group.
- `GET /api/v1/layouts/:id/channels?group_id=&q=&hidden=` — Paginated/virtualized channel list.
- `POST /api/v1/layouts/:id/channels/bulk-add` — Add provider channels to a group.
- `POST /api/v1/layouts/:id/channels/duplicate` — Duplicate selected channels into a target group.
- `PATCH /api/v1/layouts/:id/channels/bulk-edit` — Bulk rename, regex format, hide/unhide, renumber, or assign EPG/AED.
  - Supports `"dry_run": true` to return a before/after preview without writing to DB.

### EPG & AEDs
- `GET /api/v1/epg/sources` / `POST /api/v1/epg/sources` — Manage XMLTV & Curated EPG sources.
- `GET /api/v1/epg/channels?q=&country=&source_id=` — Search EPG channels (fuzzy trigram search).
- `POST /api/v1/layouts/:id/epg/auto-map` — Run waterfall auto-mapper on unmapped channels.
- `GET /api/v1/aed/profiles` / `POST /api/v1/aed/profiles` — Manage AED rules.
- `POST /api/v1/aed/test` — Test regex + sports matcher against sample channel names; returns preview XMLTV programmes.

### Cloud Sync & Users
- `GET /api/v1/cloud/oauth/:provider/start` — Begin Dropbox or Google Drive OAuth2 flow.
- `GET /api/v1/cloud/oauth/:provider/callback` — Complete OAuth2 and store encrypted tokens.
- `POST /api/v1/cloud/targets` — Configure scheduled sync target for a layout.
- `POST /api/v1/cloud/targets/:id/run` — Trigger immediate build & upload.
- `GET /api/v1/users` / `POST /api/v1/users` — Multi-user management & credential mapping.

## 2. Xtream Codes (XC) API Server Contracts

The XC server must strictly conform to legacy Xtream Codes schemas so third-party IPTV players work out-of-the-box.

### A. Authentication & Server Info
`GET /player_api.php?username={u}&password={p}` (no `action` param)

```json
{
  "user_info": {
    "username": "alice",
    "password": "secret",
    "message": "Welcome to StreamForge",
    "auth": 1,
    "status": "Active",
    "exp_date": "1893456000",
    "is_trial": "0",
    "active_cons": "0",
    "created_at": "1735689600",
    "max_connections": "2",
    "allowed_output_formats": ["m3u8", "ts"]
  },
  "server_info": {
    "url": "xc.yourdomain.com",
    "port": "8080",
    "https_port": "443",
    "server_protocol": "https",
    "rtmp_port": "0",
    "timezone": "America/New_York",
    "timestamp_now": 1765748280,
    "time_now": "2026-12-14 16:38:00"
  }
}
```

### B. Live Categories
`GET /player_api.php?username={u}&password={p}&action=get_live_categories`

```json
[
  {
    "category_id": "101",
    "category_name": "US Sports",
    "parent_id": 0
  }
]
```

### C. Live Streams
`GET /player_api.php?username={u}&password={p}&action=get_live_streams[&category_id=101]`

```json
[
  {
    "num": 201,
    "name": "ESPN HD",
    "stream_type": "live",
    "stream_id": 10042,
    "stream_icon": "https://xc.yourdomain.com/logos/espn.png",
    "epg_channel_id": "espn.us",
    "added": "1735689600",
    "category_id": "101",
    "custom_sid": "",
    "tv_archive": 0,
    "direct_source": "",
    "tv_archive_duration": 0
  }
]
```

> **Client Quirk Note:** `num` and `stream_id` MUST be JSON integers; `category_id` MUST be a JSON string.

### D. Short EPG & Simple Data Table
- `action=get_short_epg&stream_id={id}&limit=4`
- `action=get_simple_data_table&stream_id={id}`
- Must Base64-encode `title` and `description` fields as required by the XC protocol.

### E. VOD & Series Passthrough
- `action=get_vod_categories`, `get_vod_streams`, `get_vod_info&vod_id={id}`
- `action=get_series_categories`, `get_series`, `get_series_info&series_id={id}`
- Fetch from user's configured `vod_source_id` upstream XC server, cache in Redis (TTL 15 min), filter by `allowed_vod_cats` / `allowed_series_cats`, and return upstream JSON.

### F. Curated Catalog Threads
- `GET /api/v1/metadata/catalog/settings` / `PUT /api/v1/metadata/catalog/settings` — Read or update redacted Trakt credential state; supplied credentials are encrypted at rest.
- `GET /api/v1/metadata/catalog/threads` / `POST /api/v1/metadata/catalog/threads` — List or create curated movie/show threads backed by a Trakt API path or ChillLink-compatible JSON feed URL.
- `POST /api/v1/metadata/catalog/threads/{id}/sync` — Fetch and atomically replace a thread's cached items after a successful provider response.
- `GET /api/v1/metadata/catalog/threads/{id}/items?limit=12` — Read normalized cached items for a thread.
- `POST /api/v1/metadata/catalog/threads/{id}/match` — Snapshot a selected XC source catalog and match it to the thread by IMDb/TMDB ID, exact title/year, or review-only fuzzy title. The request accepts `{ "source_id": "uuid", "auto_approve_exact": true }`.
- `GET /api/v1/metadata/catalog/threads/{id}/matches?source_id=uuid` / `PATCH /api/v1/metadata/catalog/matches/{matchId}` — Review and approve or reject source matches. Fuzzy matches are not playable until approved.
- `GET /api/v1/watch/catalog-threads/{threadId}/items?source_id=uuid&media_type=movie|series` — Viewer-safe list of approved curated items containing only the existing XC media type and upstream ID needed by the playback routes. Credentials and direct stream URLs are never returned.
- `DELETE /api/v1/metadata/catalog/threads/{id}` — Delete custom threads; built-in system threads cannot be deleted.
- Curated catalog items remain separate from raw `provider_channels` and XC passthrough data. A failed sync preserves the previous item set.

### G. M3U, XMLTV, & Stream Routing
- `GET /get.php?username={u}&password={p}&type=m3u_plus&output=ts` → Streams trimmed M3U8.
- `GET /xmltv.php?username={u}&password={p}` → Streams trimmed XMLTV (supports `Accept-Encoding: gzip`).
- `GET /live/{u}/{p}/{stream_id}.{ext}` → Validates user, resolves upstream stream URL (with user's upstream credentials), and issues `302 Found` (or proxies stream if `proxy_streams = true`).
- `GET /movie/{u}/{p}/{vod_id}.{ext}` & `GET /series/{u}/{p}/{episode_id}.{ext}` → Routes to upstream VOD/Series URL via `302 Found` or proxy.
- `POST /api/v1/sundayroom/destinations/{id}/publish-layout` → Builds a complete metadata-only SundayRoom manifest from a selected layout and publishes it with bounded retries; playback URLs are not persisted or transmitted.
- `GET /api/v1/sundayroom/destinations/{id}/history?limit=20` → Returns recent immutable publish acknowledgements for the destination; `limit` must be 1–100.
