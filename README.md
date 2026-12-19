# StreamForge — Self-Hosted IPTV Editor & Xtream Codes Server

A self-hosted, multi-user IPTV playlist & EPG studio and Xtream Codes API server with streaming M3U/XC/XMLTV ingestion, virtualized drag-and-drop editing, US Region/State local programming builder, Live Stream Quality deduplication (Deduplicate All / Hide SD When HD Exists), Shared-Tuner stream multiplexing, AI EPG Studio, Advanced EPG Dummies (AEDs), Content & IMDb Metadata Hub (TMDB + Official IMDb Ratings + OMDb), Subtitles & VOD Studio (OpenSubtitles/SubDL/AI Translation/HLS CC injection), Easy TV Setup QR codes, Full-Screen Watch Portal, and Dropbox/Google Drive cloud sync.

## Tech Stack

- **Backend & XC Server:** Go 1.23+ (`chi`, `pgx/v5`, `asynq`, `robfig/cron`, `go-redis/v9`)
- **Frontend:** React 18, TypeScript (strict), Vite, Tailwind CSS, TanStack Query, TanStack Virtual, `dnd-kit`
- **Database & Queue:** PostgreSQL 16 (`pgcrypto`, `pg_trgm`, `JSONB`) + Redis 7
- **Deployment:** Docker, Docker Compose, and optional Caddy 2 automatic HTTPS reverse proxy

## Local Quick Start

1. Copy `.env.example` to `.env` and fill in `JWT_SECRET` and `MASTER_ENCRYPTION_KEY` (generate 32-byte hex keys via `openssl rand -hex 32`).
2. Start the full stack:
   ```bash
   docker compose up -d --build
   ```
3. Open **http://localhost:3000** and sign in with `ADMIN_USERNAME` / `ADMIN_PASSWORD` from `.env`.
4. *(Optional)* Populate a sample M3U, XMLTV, PPV/AED profile, and curated layout to explore the UI & XC endpoints:
   ```bash
   python3 scripts/seed_demo.py
   ```

The backend exposes `GET /healthz` for lightweight liveness checks and `GET /readyz` for dependency readiness. The readiness response verifies both PostgreSQL and Redis and returns HTTP 503 with per-dependency status when either service is unavailable.

## Production HTTPS Deployment (Caddy Automatic TLS)

1. Point your DNS A/AAAA record (e.g. `iptv.yourdomain.com`) to your server.
2. In `.env`, set:
   ```env
   DOMAIN=iptv.yourdomain.com
   ACME_EMAIL=you@yourdomain.com
   PUBLIC_BASE_URL=https://iptv.yourdomain.com
   DROPBOX_REDIRECT_URI=https://iptv.yourdomain.com/api/v1/cloud/oauth/dropbox/callback
   GOOGLE_REDIRECT_URI=https://iptv.yourdomain.com/api/v1/cloud/oauth/google_drive/callback
   ```
3. Launch with the production HTTPS overlay (closes direct Postgres/Redis/backend/frontend host ports and exposes only Caddy on 80/443):
   ```bash
   docker compose -f docker-compose.yml -f docker-compose.prod.yml up -d --build
   ```

## Documentation

- [`AGENTS.md`](./AGENTS.md) / [`.antigravity/rules.md`](./.antigravity/rules.md) — Architecture guardrails
- [`docs/PRD.md`](./docs/PRD.md) — Product requirements (F1–F11)
- [`docs/ARCHITECTURE.md`](./docs/ARCHITECTURE.md) — System architecture & pipelines
- [`docs/DATABASE_SCHEMA.sql`](./docs/DATABASE_SCHEMA.sql) — PostgreSQL 16 schema
- [`docs/API_CONTRACTS.md`](./docs/API_CONTRACTS.md) — Editor REST & Xtream Codes API contracts
- [`docs/AED_AND_EPG_SPEC.md`](./docs/AED_AND_EPG_SPEC.md) — Two-line EPG, AEDs & curated EPG spec
- [`docs/IMPLEMENTATION_PLAN.md`](./docs/IMPLEMENTATION_PLAN.md) — Completed Phases 1–5 checklist
