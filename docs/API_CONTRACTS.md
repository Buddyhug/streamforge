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

### F. M3U, XMLTV, & Stream Routing
- `GET /get.php?username={u}&password={p}&type=m3u_plus&output=ts` → Streams trimmed M3U8.
- `GET /xmltv.php?username={u}&password={p}` → Streams trimmed XMLTV (supports `Accept-Encoding: gzip`).
- `GET /live/{u}/{p}/{stream_id}.{ext}` → Validates user, resolves upstream stream URL (with user's upstream credentials), and issues `302 Found` (or proxies stream if `proxy_streams = true`).
- `GET /movie/{u}/{p}/{vod_id}.{ext}` & `GET /series/{u}/{p}/{episode_id}.{ext}` → Routes to upstream VOD/Series URL via `302 Found` or proxy.
- `POST /api/v1/sundayroom/destinations/{id}/publish-layout` → Builds a complete metadata-only SundayRoom manifest from a selected layout and publishes it with bounded retries; playback URLs are not persisted or transmitted.
- `GET /api/v1/sundayroom/destinations/{id}/history?limit=20` → Returns recent immutable publish acknowledgements for the destination; `limit` must be 1–100.

### Live format selection and refresh behavior

Migration 0016 records URL provenance separately from encrypted addresses. Refresh each source once after upgrading. Until then, existing links are treated as fixed and their paths are never rewritten for format selection.

- Redirect mode honors a request for TS or HLS on XC paths generated by the importer. The provider may still reject an unavailable rendition. A request without an extension preserves the stored URL. No preliminary stream connection is made.
- For provider-supplied URLs, extension matching uses only the URL path. If the primary cannot serve the requested format, the first active compatible backup that is not marked offline is used. A known mismatch with no such backup returns HTTP 406 with no redirect. The server leaves unrecognized formats opaque. Configured per-user credential substitution still applies. Treat playlists and redirect destinations as secrets.
- The live relay is TS-only. It skips upstream responses labeled as playlists or starting with `#EXTM3U` and tries the next eligible backup. It does not rewrite HLS segment addresses. Known fixed HLS channels are omitted from proxy live lists and proxy M3U output after refresh. Explicit HLS requests to a proxy return 406. Redirect accounts still support HLS. Movies and series keep their existing routes.
- A refresh with no channels, a dangling final M3U entry or an incomplete XC array fails without replacing the lineup. A valid shorter lineup deactivates absent channels. A partial XMLTV update retains unexpired programmes for channels without new listings. A channel-only catalog is accepted when there is no active schedule to replace.

For a loopback-only smoke test, run `python3 scripts/test_live_fixture.py` from the repository root with FFmpeg (libx264) and FFprobe. For a routing test against a disposable test database, set `TEST_DATABASE_URL` and run `go test -count=1 -v ./internal/xc -run TestLiveFixtureRedirects` from `backend`. Backend CI installs FFmpeg and runs both checks. A local integration run skips the decode test if the database or media tools are missing. The fixture uses temporary silent test patterns and dummy credentials. Never use a production database for tests.
