# Agent collection ideas

Organizational notes on building agent-driven data collection for Bumped. Captured 2026-12-29; these are candidate directions, not commitments.

The storage layer is described in PR #62 (`restaurant_photos`, `restaurant_reviews`, `restaurant_metadata` in migration 00005; legacy photo backfill in 00006; `internal/media` + `MEDIA_DIR` photo ownership; the uniform `GET /api/v1/photo/{id}/image` endpoint), which is still open and unmerged. Everything below assumes that work lands and builds on top of it. The API surface is deliberately dumb (rows in, rows out); the leverage is in what surrounds it.

## 1. Ingestion ergonomics (make agents cheap to run)

- **Idempotent upserts / dedupe keys per kind.** Re-running an agent currently duplicates photos and reviews. Natural keys would fix it: photos on `(restaurant_id, url)` or a content hash of stored bytes; reviews on `(restaurant_id, source_url, author)`; metadata already upserts on `(restaurant_id, key)`. Agents then retry safely, which matters because scraping fails halfway. Follows the `bumped-db` skill path (migration + constraints). Open question: exact dedupe semantics per kind.
- **Batch/bundle ingest**: one transactional endpoint per restaurant accepting a mix of photos/reviews/metadata, so a research pass lands atomically instead of N round-trips.
- **Optional ingest credential**: env-gated shared-secret header (same pattern as `MEDIA_DIR`). The app is private/local-first and unauthenticated today; the moment non-human writers exist, this is cheap insurance.
- **Thin agent client**: `bumped-cli ingest` reading a manifest JSON (or a directory of scraped artifacts) and pushing bundles through the store directly — same cobra pattern as existing commands, with a dry-run mode against a temp DB. A reference collector script under `agents/` proves the loop end-to-end and becomes the template future collectors copy.

## 2. Collection orchestration (let agents decide what to collect)

- **Coverage endpoint**: `GET /api/v1/restaurant/{id}/coverage` → counts + last-collected timestamp per kind. An orchestrating agent polls it to pick the next restaurant ("fill the emptiest gaps first" becomes a query).
- **Gaps work queue**: `GET /api/v1/gaps?kind=reviews` ranking restaurants by how little collected data they have. The database becomes the agent's todo list. Mostly store queries + one route + OpenAPI (~100 lines incl. tests).
- **Staleness conventions**: reserved metadata keys (`collected_by`, `collected_at`, `expires_at`) plus a `?stale=true` listing filter; hours/prices rot, photos less so. A startup or scheduled flagging job can follow the existing `BackfillEmbeddings` background pattern.
- **Delta-aware enrichment**: before scraping, an agent checks existing coverage via the API and collects only deltas.

## 3. Provenance & quality (make collected data trustworthy)

- **Structured provenance**: promote free-text `source` toward a small registry (agent name/version, type = agent/scrape/human, confidence 0–1); separate `collected_at` from `published_at`. UI can show "collected by research-agent, 80% confidence".
- **Conflict detection & adjudication**: when two sources disagree (ratings, hours, URLs), surface conflicts for human resolution — even a simple `bumped-cli conflicts` counting near-duplicate reviews per restaurant is a start. "Highest confidence wins" vs "keep both" is a policy decision to make when it first bites.
- **Verification workflow**: a status column (`collected → verified → rejected`) set by a human or a second critic agent; search/UI prefer verified data. Mirrors how embeddings already distinguish machine-managed state.

## 4. Consumption (make the data useful beyond the detail page)

- **Index collected data into search**: review bodies and photo captions are outside `search_text`/FTS5 and the embedding pipeline today. Extending `searchDoc` enables "find places reviewers mention truffle" via the existing hybrid search. Caveat from AGENTS.md: changing `searchDoc` does not retroactively update existing rows — they keep old docs until touched or re-backfilled.
- **Incremental read API**: cursor-paginated export (`GET .../collected-data?kind=review&since=...`) so agents (or a summarizing second agent) pull deltas instead of re-reading everything.
- **Digest generation**: a periodic job or CLI command that summarizes a restaurant's reviews into attributed prose written back as metadata (`summary`, `summary_generated_by`). Generated content must stay clearly attributed so it never masquerades as a real review.

## 5. Frontends

- **TUI browse mode**: `bumped-cli browse` listing restaurants, opening a detail pane, rendering photos inline via the Kitty graphics protocol using the unified image endpoint, scrolling reviews. The image endpoint (bytes-or-redirect, one stable origin) was built for exactly this; terminals don't fetch remote URLs themselves, so byte ownership at ingest is what makes terminal display reliable.

## Recommended sequence

1. **Idempotency + batch ingest** first — without dedupe, agent retries poison the data.
2. **Gaps/coverage endpoints** next — cheap, and immediately makes collection autonomous (the DB directs the work).
3. **Search indexing** of reviews/captions — closes the loop: agents find what's missing, collect safely, results become searchable.
4. Provenance/verification when multiple agents or humans start disagreeing.