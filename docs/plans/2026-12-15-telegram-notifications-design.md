# Design: replace Twilio SMS with Telegram notifications

**Date:** 2026-12-15

**Status:** Approved for design documentation; implementation deferred

**Repositories:** `stebennett/bin-notifier`, then `stebennett/home-lab-k8s`

## Goal and decisions

Replace the SMS/Twilio transport with a dedicated Telegram bot messaging Steve's private chat. The existing notification triggers, exact text, number of messages, dry-run behaviour, partial-failure handling, and CronJob schedule remain unchanged. There is no dual-run or SMS fallback. The MCP server continues to serve collection information and does not send notifications. Steve accepts duplicate notifications if Kubernetes retries a partially completed job. Implementation comes later as separate, unmerged PRs assigned to `stebennett`; this document does not authorize immediate implementation or deployment.

## Current behaviour and coupling

`cmd/notifier/main.go` loops through locations, scrapes the council's confirmed dates, and sends one message for all bins due tomorrow at a location. If none are due but the configured schedule expects collection tomorrow, it sends a separate warning per matching schedule entry. A scrape or send failure records an error for that location, continues other locations, and causes a nonzero process exit. `Notifier` injects an `SMSClient`; `NotificationResult.SMSSent` and the test suite refer to SMS. `pkg/config/config.go` requires `from_number` and `to_number` for the notifier and reads `BN_FROM_NUMBER` / `BN_TO_NUMBER` fallbacks. `LoadConfigForMCP` validates only location data. `pkg/clients/twilioclient.go`, `go.mod`, docs, examples, and tests also mention Twilio. A legacy `run_notifier.sh` uses obsolete flags and should not be presented as a working runner.

The locally inspected home-lab checkout (commit `8d0c066`, 2026-08-09) has `applications/bin-notifier/cronjob.yaml` with schedule `0 18 * * *`, `OnFailure`, image `4.0.1`, and Twilio/phone-number environment references backed by `OnePasswordItem` `vaults/HomeLab/items/bin-notifier`; `configmap.yaml` holds location schedules, and a separate MCP Deployment uses the same config. **This local checkout is old and is not evidence of the currently deployed manifests.** Refresh and inspect the private repository and live GitOps configuration before its implementation PR. Do not change schedule, `timeZone`, restart policy, or location data as part of this transport migration. In particular, a literal `0 18 * * *` with no declared time zone is not a promise of 18:00 Europe/London throughout the year.

## Recommended approach

Use a small `net/http` client for the Telegram Bot API `sendMessage` endpoint, not an additional SDK or a generic multi-provider notification framework. The sender accepts a destination chat ID, text, and dry-run signal; the bot token is configured once at construction. Preserve the existing notification orchestration and per-warning sends; rename transport-specific interfaces/results to neutral names where needed. Send plain text without a parse mode, so punctuation in existing messages has no markup semantics. No webhook, inbound bot server, polling loop, or other persistent service is needed for daily delivery.

The Telegram Bot API requires the user to message the bot first. Steve creates a dedicated bot and starts its private chat. Determine and verify the private chat ID through a controlled onboarding step (for example, `getUpdates` after `/start`) without printing the token or unrelated update contents. A test message is a real external send and requires Steve's go-ahead at rollout time. Bot API requests use HTTPS; the endpoint URL includes the token, so redact URLs and never print request bodies containing secrets. Bound network calls with an HTTP timeout. Treat network/timeouts, non-successful HTTP status, malformed responses, and JSON `ok: false` as errors; do not regard a 200 response alone as delivered. Keep API error output bounded and sanitized so it cannot expose the token. No application-level retry or deduplication is required; retain the existing CronJob retry behaviour and error exit semantics.

## Configuration and deployment

- Require `BN_TELEGRAM_BOT_TOKEN` and `BN_TELEGRAM_CHAT_ID` as notifier environment variables. Keep the chat ID as a string so it is not lost through numeric conversion. Do not put either value in YAML, source, logs, test fixtures, CI variables, or PR descriptions. Tests use inert placeholders.
- Remove notifier validation and environment fallbacks for phone numbers, the `from_number` / `to_number` YAML fields, Twilio construction and dependency, and transport-specific user documentation. Keep `LoadConfigForMCP` independent of messaging credentials; the MCP pod must not receive the bot token.
- Preserve `BN_DRY_RUN`, `BN_CONFIG_FILE`, and `BN_TODAY_DATE`. A dry run must make no Telegram network call and should display the intended destination and message safely; require placeholders for token/chat ID if normal notifier startup validation requires them, matching today's requirement for dummy phone numbers in dry runs.
- In the refreshed home-lab repository, add token and chat-ID fields to the existing `bin-notifier` 1Password item, map them to the CronJob only, and remove Twilio/phone-number env references in the same rollout change. Do not expose credential values in Git. Leave the MCP Deployment and schedule unchanged. Do not delete old 1Password fields until the new transport is verified; cleanup can follow without dual-running transports.
- Sequence: merge/release the application PR first, provision bot credentials privately, then update the infrastructure image and env references in the separate infrastructure PR. Steve is the merge gate for both. Avoid changing the live CronJob to a new configuration before the matching image and credentials are available. Verify one authorized test send and the first scheduled job after rollout; no claim of delivery follows solely from a green build.

## Verification and acceptance criteria for later implementation

1. Existing cases remain behaviourally identical: one combined message for scraped bins due tomorrow; separate warning messages for each matching expected schedule when no bins are due; no send otherwise; exact current text and location prefix; errors on one location do not prevent later locations.
2. Unit tests cover config required/missing token and chat ID, MCP location-only loading, plain-text request fields, dry-run with zero HTTP calls, successful Telegram envelope, non-2xx, `ok: false`, malformed JSON, and network/timeout errors. Use an injected HTTP client or local test server; never call the real API from CI.
3. Build and test both notifier and MCP binaries; update README, example configuration, local guidance, and obsolete SMS references. No Twilio import or dependency remains in the notifier.
4. Refresh the infrastructure base; verify CronJob env/secret keys, image version, unchanged schedule and `OnFailure`, and absence of bot secrets in the MCP pod. Run the repository's configuration checks. PRs are assigned to Steve, reviewed, and remain unmerged for him.
5. Once Steve has created and started the bot and authorized a live test, confirm the real private-chat message, then observe a scheduled job and its logs without exposing credentials. Duplicate messages on retry are explicitly acceptable.

## Non-goals and risks

No message formatting redesign, schedule or timezone correction, failure-alert channel, SMS fallback, idempotency store, or inbound Telegram commands. Existing scraper/site reliability remains outside this change. The bot token is credential material and must be stored and rotated through the existing secret-management path. Telegram `sendMessage` reports API acceptance; end-user device delivery cannot be guaranteed from this process. The current infrastructure snapshot must be revalidated before deployment planning.

## Reference

Telegram's official Bot API documents `sendMessage`, `getUpdates`, the HTTPS request format, and response `ok` semantics: https://core.telegram.org/bots/api. Bot introduction documents the requirement that the user message the bot first: https://core.telegram.org/bots.
