# SundayRoom integration proposal

## Product boundary

StreamForge is the operator control plane: it manages sources, schedules, metadata, layouts, alerts, and publishing readiness.

SundayRoom is the viewer-facing experience: it consumes a published lineup and presents channels, programs, artwork, subtitles, and playback states.

The first integration should be an explicit publish contract. StreamForge must not claim that a lineup is live in SundayRoom until the receiving service acknowledges the publish.

## Shared contract

StreamForge should publish a versioned manifest containing:

- `channelId`, display name, logo, and ordering
- current and upcoming programs with start/end timestamps
- playback URL references after SSRF and provider validation
- artwork and subtitle references with stable IDs
- layout/theme metadata shared by both products
- `revision`, `publishedAt`, and an idempotency key

SundayRoom should acknowledge the revision with a status of `accepted`, `rejected`, or `superseded`, plus an optional diagnostic message. Retries must reuse the same idempotency key.

## Operator workflow

1. StreamForge validates the draft lineup.
2. The operator previews the viewer-facing result.
3. StreamForge publishes a new immutable revision.
4. SundayRoom acknowledges receipt and activation.
5. StreamForge displays the acknowledgement and retains the revision history.

The UI should use the label **Publish to SundayRoom** only when a configured destination exists. Otherwise it should continue to show the local viewer preview and explain that no destination is connected.

## Safety and ownership

- Keep credentials encrypted using the existing secret-storage rules.
- Keep outbound destination validation and SSRF protections in the publishing path.
- Treat SundayRoom as the owner of viewer playback/session state.
- Treat StreamForge as the owner of editorial schedule and publishing state.
- Never silently overwrite an active revision; surface conflicts to operators.

## Suggested implementation sequence

1. Add the manifest and acknowledgement schemas, with contract tests.
2. Add a destination configuration and encrypted credential flow.
3. Add publish, retry, acknowledgement, and revision history APIs.
4. Replace the current viewer-preview copy with destination-aware publish states.
5. Run an end-to-end acceptance test against a SundayRoom staging endpoint.

This proposal does not imply that SundayRoom is currently connected.
