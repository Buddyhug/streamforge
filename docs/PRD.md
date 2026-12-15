# Product Requirements Document (PRD)

## 1. Product Vision

Build a self-hosted, multi-user IPTV playlist and EPG editor with automated cloud publishing and a built-in Xtream Codes (XC) API server. Users can ingest unlimited IPTV sources and external XMLTV guides, curate lightweight custom layouts, enrich sports/PPV channels with dynamic dummy EPGs, and distribute tailored Live TV, EPG, VOD, and Series feeds to multiple end-users.

## 2. Feature Requirements & Acceptance Criteria

### F1. Unlimited Sources & Layouts
- **Requirement:** Users can add an unlimited number of IPTV sources (M3U URL, uploaded M3U file, or Xtream Codes API credentials) and external XMLTV EPG sources (`.xml`, `.xml.gz`, `.zip`). Users can create unlimited custom Layouts combining channels from any subset of sources.
- **Acceptance Criteria:**
  - Ingesting a 100,000-channel M3U completes in <15 seconds with <150 MB RAM.
  - Ingesting a 250 MB `.xml.gz` EPG completes in <60 seconds with <250 MB RAM.
  - A single layout can freely mix channels from 3+ distinct providers.

### F2. Channel & Group Editing
- **Requirement:** Full CRUD and bulk manipulation of categories (groups) and channels inside a layout:
  - Reorder groups and channels (drag-and-drop and numeric position).
  - Rename, merge groups, hide/unhide channels or entire groups, and duplicate channels into multiple groups.
  - Bulk-formatting pipeline: find/replace (literal & regex), strip prefixes/suffixes, trim whitespace, case conversion (Title/Upper/Lower), tag stripping (`FHD`, `4K`, `HEVC`, `US |`).
  - Auto-renumbering: assign starting channel numbers per layout or per group (e.g., Sports start at 200) with configurable step increments.
- **Acceptance Criteria:**
  - All edits persist without altering the underlying provider snapshot.
  - Bulk-formatting shows a live preview of before/after channel names before committing.

### F3. Auto-Syncing Categories
- **Requirement:** Custom layout groups can be linked to one or more upstream provider categories. When a source syncs, newly discovered provider channels matching the linked category (and optional regex include/exclude filters) are automatically added to the custom group.
- **Acceptance Criteria:**
  - Newly added channels automatically inherit the group's default formatting rules, auto-numbering, and EPG auto-mapping.
  - Channels explicitly hidden or deleted by the user are not re-added on subsequent syncs (tracked via tombstone/exclusion list).

### F4. Trimmed M3U & XMLTV Output
- **Requirement:** Export lightweight, valid M3U8 and gzipped XMLTV (`.xml.gz`) files per layout (and per user) containing only enabled/visible channels and only the `<channel>` and `<programme>` entries referenced by those channels within the configured time window (default: -1 day to +7 days).
- **Acceptance Criteria:**
  - Hidden channels and unreferenced EPG channel IDs are completely excluded from output files.
  - Output streams directly to disk/HTTP response without buffering the entire XML in RAM.

### F5. External EPG & Logo Customization
- **Requirement:**
  - Map any channel to any EPG channel from external XMLTVs, built-in curated EPGs, or AED templates.
  - Tiered auto-mapper: exact `tvg-id` → normalized name → PostgreSQL `pg_trgm` fuzzy match.
  - Two-line program titles: configurable template allowing `<title>` to include a newline (`\n`) or subtitle/episode formatting (e.g., `{{title}}\n{{episode_num}} - {{sub_title}}`).
  - Logo customization: replace logos via external URL, local upload, or built-in logo library search; optional local logo caching/proxying.
- **Acceptance Criteria:**
  - Manual EPG overrides are never overwritten by subsequent auto-mapping runs.
  - Two-line titles render valid XML-escaped newlines in generated XMLTV files.

### F6. Scheduled Cloud Sync (Dropbox & Google Drive)
- **Requirement:** Connect Dropbox and/or Google Drive via OAuth2. Configure daily (or custom cron) automated pipelines that refresh sources, run auto-sync & AED generation, build trimmed M3U & `.xml.gz` files, and upload/overwrite them in the cloud while preserving persistent share/download URLs.
- **Acceptance Criteria:**
  - OAuth refresh tokens renew automatically without user intervention.
  - Sync history logs show timestamps, duration, channels added/removed, and upload status/errors.

### F7. Multi-User Management
- **Requirement:** Admins can create multiple end-users, assign one or more custom layouts to each user, and map either shared provider credentials or per-user dedicated provider credentials (username/password substitution in stream URLs).
- **Acceptance Criteria:**
  - User A and User B can share the exact same curated layout while their exported M3U/XC streams authenticate upstream using their own distinct provider credentials.
  - Each user gets unique M3U, XMLTV, and XC Server credentials.

### F8. Built-in Curated EPG Database Support
- **Requirement:** In-app EPG catalog browser supporting a centralized curated multi-day EPG feed service (configurable upstream API/CDN endpoint with API key/subscription token, plus local caching and region/country filtering).
- **Acceptance Criteria:**
  - Users can browse curated EPG channels by country/category and assign them with one click.
  - Curated EPG delta/compressed updates sync automatically on schedule.

### F9. Advanced EPG Dummies (AEDs)
- **Requirement:** Regex and Sports/League tools that dynamically generate guide data for live events, PPV, and sports channels lacking standard EPGs.
  - Parse event titles, matchups, dates, and start times from dynamic provider channel names using reusable regex profiles.
  - Optionally enrich parsed matchups against sports schedule APIs (e.g., TheSportsDB / pluggable sports providers) to fetch exact start/end times, league names, venues, and descriptions.
  - Generate synthetic `<programme>` blocks and customizable fallback/filler blocks outside event windows.
- **Acceptance Criteria:**
  - Live regex tester in the UI lets users test a pattern against sample channel names and preview generated XMLTV `<programme>` blocks.

### F10. Self-Hosted Xtream Codes (XC) API Server
- **Requirement:** Built-in XC-compatible HTTP server exposing each user's custom Live TV layout and trimmed EPG alongside full VOD and Series passthrough from upstream XC providers.
- **Acceptance Criteria:**
  - Compatible with major IPTV clients (TiviMate, IPTV Smarters, Televizo, UHF, Kodi).
  - Supports `player_api.php`, `xmltv.php`, `get.php`, `/live/...`, `/movie/...`, and `/series/...`.
  - Supports HTTP 302 Redirect mode (default, zero media bandwidth) and optional Stream Proxy mode.
  - Allows admins to toggle which upstream VOD/Series categories are visible per user.

### F11. Expanded EPG & Layout Controls
- **Requirement:** Granular per-channel and per-layout controls:
  - Per-channel EPG time-shift offset (in minutes, e.g., `+60`, `-180`).
  - Custom EPG description templates (prepend original air date, `[LIVE]`, `[NEW]`, rating, season/episode).
  - Catchup / timeshift M3U attribute preservation (`catchup`, `catchup-days`, `catchup-source`).
  - Layout cloning, JSON backup/restore of layouts, and channel backup/failover stream linking.
