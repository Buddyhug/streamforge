# Agentic Development Rules & Guardrails

Read this file before writing any code. Every implementation decision must adhere to these constraints.

## 1. Non-Negotiable Architecture Rules

- **Streaming Parsers Only:** IPTV M3U playlists can exceed 100,000+ channels and XMLTV files can exceed 300 MB. NEVER use `io.ReadAll`, `xml.Unmarshal` on whole files, or DOM-based XML parsers. Always use streaming `bufio.Scanner` (with expanded buffer size) for M3U and `xml.NewDecoder` token streaming for XMLTV, batch-inserting into PostgreSQL via `pgx.CopyFrom` (chunks of 2,000–5,000 rows).
- **Separate Raw vs. Custom Data:** Never mutate `provider_channels` or `provider_categories` with user edits. All custom names, numbers, logos, group assignments, hidden flags, and EPG overrides live exclusively in `layout_groups` and `layout_channels`.
- **Virtualized Frontend Grids:** Channel tables MUST use `@tanstack/react-virtual` (or equivalent row virtualization). Rendering >500 raw DOM rows is prohibited.
- **Security & Secrets:** Encrypt all upstream IPTV credentials (passwords, M3U URLs with embedded tokens) and OAuth2 tokens (Dropbox, Google Drive) at rest using AES-256-GCM with `MASTER_ENCRYPTION_KEY` from the environment. Never log raw stream URLs containing passwords or OAuth tokens.
- **No Permanent Data Loss on Provider Glitch:** If a provider temporarily drops a channel during a sync, set `is_active = false` on `provider_channels` rather than cascading a delete to `layout_channels`.

## 2. Code Style & Quality

### Backend (Go)
- Structure cleanly under `backend/cmd/server` and `backend/internal/{config,db,crypto,ingest,epg,aed,layout,export,xc,cloud,worker,api}`.
- Use `context.Context` everywhere for cancellation and timeouts.
- Return structured JSON errors (`{"error": {"code": "...", "message": "..."}}`) for the Editor REST API, while strictly matching Xtream Codes legacy JSON formats on XC endpoints.
- Write unit tests for M3U parsing, XMLTV streaming, bulk regex transforms, AED event parsing, and XC JSON serialization.

### Frontend (React + TypeScript)
- Strict TypeScript (`"strict": true`). No `any` types for API models.
- Use React Query (`@tanstack/react-query`) for server state and optimistic updates on drag-and-drop / inline edits.
- Keep bulk edit operations transactional (preview diff before applying to thousands of channels).

## 3. Execution & Verification Workflow

- Follow `docs/IMPLEMENTATION_PLAN.md` strictly phase by phase. Do not skip ahead to Phase 4/5 before Phase 1 tests pass.
- After each task:
  - Run backend tests: `cd backend && go test ./...`
  - Run frontend typecheck & build: `cd frontend && npm run typecheck && npm run build`
  - Verify migrations apply cleanly against PostgreSQL 16.
- Keep `docs/IMPLEMENTATION_PLAN.md` updated by checking off completed items (`[x]`).
