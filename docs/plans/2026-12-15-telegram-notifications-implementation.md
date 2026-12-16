# Telegram Notifications Implementation Plan

> **For implementer:** Use TDD throughout. Write a failing behaviour test first, watch it fail for the intended reason, implement the minimum, and rerun the target and full suite. Human merge gate: open two PRs assigned to `stebennett`; never merge or deploy.

**Goal:** Replace Twilio SMS with private-chat Telegram Bot API delivery while preserving the exact existing notifications and Kubernetes schedule.

**Architecture:** `cmd/notifier` keeps the scrape/decision loop and injects a transport-neutral sender. A small `pkg/clients` HTTP client sends plain text through `sendMessage`, with credentials and destination from notifier-only environment variables. The MCP config loader remains location-only. The home-lab CronJob maps two keys from its existing 1Password item without exposing the bot token to the MCP Deployment.

**Tech stack:** Go 1.27 stdlib HTTP, YAML v3, testify, GitHub Actions, Kubernetes/Argo CD/1Password operator.

**Approved design:** `docs/plans/2026-12-15-telegram-notifications-design.md`.

**Execution baseline:** App `origin/main` = `18fdd55506ab082aadf978b1a1d08bcd2239e8a1`; refreshed home-lab `origin/main` = `babf0716b0c42eebcc52097f4f97afc18915038f`. Go `/home/hermes/.hermes/tools/go1.27.0/bin/go` reports `go1.27.0 linux/arm64`. Unchanged app baseline `go test ./...` and `go build ./cmd/notifier ./cmd/server` passed. Current home-lab CronJob has `concurrencyPolicy: Forbid`, `activeDeadlineSeconds: 600`, `backoffLimit: 2`, `restartPolicy: OnFailure`, schedule `0 18 * * *` and image `4.0.1`—preserve those protections. Use isolated worktrees `/home/hermes/worktrees/bin-notifier-telegram` and `/home/hermes/worktrees/home-lab-bin-telegram`. No credentials in repository or command output.

## Task 1: Telegram sender (application)

**Files:** create `pkg/clients/telegramclient.go`, `pkg/clients/telegramclient_test.go`.

1. Write tests using an injected `http.Client` with a fake `RoundTripper` for a successful `sendMessage` POST: request path ends `/bot<dummy-token>/sendMessage`, body contains `chat_id=<chat-id>` and existing text exactly, no `parse_mode`. Test that dry-run makes zero requests. Tests should call the intended public constructor/method rather than merely testing a mock. Run `go test ./pkg/clients -run 'TestTelegram' -count=1 -v`; confirm RED from missing Telegram client API.
2. Implement a minimal client that sends application/x-www-form-urlencoded over HTTPS to Telegram; keep token out of errors/logging and set a bounded timeout. Accept `chat_id` as a string. Inject an HTTP client for tests without redirecting production calls; a fake RoundTripper can inspect a request to the real hostname without network access. Re-run the target tests to GREEN, then full `go test ./...`.
3. Add separate tests for non-2xx, JSON `ok:false`, malformed JSON, and network error/timeout. For each new case, verify RED before adding the response handling. Require HTTP success **and** `ok:true`; return bounded sanitized errors without token/request URL/body. After green run `go test ./...`; commit `feat: add Telegram Bot API sender`.

## Task 2: Notifier config and orchestration

**Files:** modify `pkg/config/config.go`, `pkg/config/config_test.go`, `cmd/notifier/main.go`, `cmd/notifier/main_test.go`; delete `pkg/clients/twilioclient.go`, `pkg/clients/twilioclient_test.go` after replacement.

1. Write config tests: notifier requires `BN_TELEGRAM_BOT_TOKEN` and `BN_TELEGRAM_CHAT_ID`; populated env loads; empty/missing variables fail; phone-number YAML and env are no longer required; `LoadConfigForMCP` requires only locations. Run `go test ./pkg/config -run 'TestLoadConfig_(Telegram|MCP)' -count=1 -v` and observe RED on missing fields/old phone validation. Implement minimum env-only config; run targeted and full tests, updating old phone-specific tests to reflect removed behaviour (do not simply delete unrelated coverage).
2. Change notifier tests to use a transport-neutral mock `Send(body,dryRun) error`, assert **exact** existing message text, one combined message when scraped collections match, separate warnings when none match, no send on other days, continued processing after a failure, error result on send failure and dry-run propagation. First observe RED due to the old `SMSClient` interface/result. Rename result field to `Sent`, replace injection with Telegram client, and preserve existing decision logic/message strings. Run `go test ./cmd/notifier -count=1 -v` then `go test ./...`.
3. Remove Twilio client/tests and `twilio-go` dependency with `go mod tidy`; build both commands using `go build ./cmd/notifier ./cmd/server`, run `go test ./...`, and check no Twilio imports remain in active code. Commit `feat: deliver bin reminders through Telegram`.

## Task 3: Documentation and release readiness

**Files:** `README.md`, `CLAUDE.md`, `Dockerfile`, `config.example.yaml` if necessary, `scripts/manual-test.sh`, `run_notifier.sh` (repair obsolete flags or retire it), `go.mod`, `go.sum`.

1. Update current usage, env/1Password provisioning and dummy dry-run examples. Historical design plans need not be rewritten. Ensure the MCP docs explicitly say it needs no Telegram credentials; preserve locations config. Update the Dockerfile HTTPS comment. Remove or repair obsolete runner instructions rather than presenting nonworking flags.
2. Run `go test ./...`, `go build ./cmd/notifier ./cmd/server`, `go vet ./...`, `git diff --check`. Check active code/docs for obsolete `TWILIO_`, `BN_FROM_NUMBER`, `BN_TO_NUMBER`, `SMS` references; historical plans may remain. Commit `docs: document Telegram bot setup and dry-run`.

## Task 4: Home-lab integration (separate repository)

**Files:** `applications/bin-notifier/cronjob.yaml` only, plus a scoped operator note if the repository has an established docs location; do not edit location schedules or MCP Deployment.

1. Confirm `origin/main` remains current and existing app spec, 1Password item path, and image/release flow. Replace the four Twilio/phone-number env entries with `BN_TELEGRAM_BOT_TOKEN` and `BN_TELEGRAM_CHAT_ID` `secretKeyRef`s from `bin-notifier-secret`. Keep `BN_DRY_RUN`, image `4.0.1` unless an actual new published image tag exists, schedule `0 18 * * *`, `concurrencyPolicy`, deadlines, backoff, resources, `restartPolicy`, and location data exactly intact.
2. Verify with a script or YAML parser against `git show origin/main:applications/bin-notifier/cronjob.yaml` that only those env entries changed; require the two new keys, no old ones, no credentials in diff, and no new token env in `deployment.yaml`. Render `applications/bin-notifier` with `kubectl kustomize` or `kustomize build` if available, otherwise use a safe YAML parser and state the limit. `git diff --check`; commit `feat: configure Telegram delivery for bin notifier`.
3. Coordinate image version: **do not open an infrastructure PR with a misleading runnable configuration** if the new app image is not published. Prefer a draft PR with a clearly marked image-tag prerequisite (and no apply), then update to an actual immutable tag/digest after the app release. Never merge either PR without Steve's decision.

## Task 5: Review and delivery

1. Have an independent spec reviewer compare both final diffs against the approved design, then a code-quality/security reviewer. Resolve important findings and rerun relevant suites on frozen heads. Check the app and infrastructure integration, including auth/secret boundary, exact text, retry acceptance, unchanged CronJob schedule/safeguards, and release-tag prerequisite.
2. Use the existing GitHub App installation token from the runtime environment; do not persist tokens in remote URLs or repository config. Push each isolated branch, create PRs against `main`, **assign `stebennett`**, and read back PR heads, file lists, bodies, assignees and exact-head CI. Do not merge.
3. PR bodies must include numbered operator prerequisites and rollout order: Steve creates/starts the bot; securely adds `BN_TELEGRAM_BOT_TOKEN` and `BN_TELEGRAM_CHAT_ID` to the existing 1Password item; app PR merges/releases; matching image is selected; infrastructure PR merges/applies only after credentials and image exist; Steve authorizes a live test message; inspect first scheduled job. No secret values in PRs. If PR CI or publication is blocked, report the precise blocker instead of claiming delivery.

**No live send or production secret change is authorized by this coding plan.**
