# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Build and Run Commands

```bash
# Build the application
go build -o bin-notifier ./cmd/notifier

# Live run (requires config.yaml, securely provisioned Telegram env vars, and recipient approval)
go run cmd/notifier/main.go -c config.yaml

# Run with dry-run mode (no Telegram API call; inert env values satisfy validation)
BN_TELEGRAM_BOT_TOKEN=dummy-bot-token BN_TELEGRAM_CHAT_ID=dummy-chat-id \
  go run ./cmd/notifier -c config.yaml -x

# Test date logic without calling Telegram
BN_TELEGRAM_BOT_TOKEN=dummy-bot-token BN_TELEGRAM_CHAT_ID=dummy-chat-id \
  go run ./cmd/notifier -c config.yaml -d 2024-01-15 -x

# Run tests
go test ./...

# Run a specific test
go test -run TestParseNextCollectionTime ./pkg/scraper/

# Build the MCP server
go build -o bin-notifier-mcp ./cmd/server

# Run the MCP server (stdio transport)
./bin-notifier-mcp -c config.yaml

# Build Docker image
docker build -t bin-notifier .

# Build MCP server Docker image
docker build -f Dockerfile.mcp -t bin-notifier-mcp .

# Run with Docker (dry-run mode)
docker run --rm \
  -e BN_TELEGRAM_BOT_TOKEN=dummy-bot-token \
  -e BN_TELEGRAM_CHAT_ID=dummy-chat-id \
  -v /path/to/config.yaml:/config.yaml:ro \
  bin-notifier -c /config.yaml -x

# Run MCP server with Docker (stdio transport, use -i for stdin)
docker run -i --rm \
  -v /path/to/config.yaml:/config.yaml:ro \
  bin-notifier-mcp -c /config.yaml
```

## Prerequisites

- Google Chrome or Chromium (required for headless web scraping)

## Environment Variables

**Telegram (required by the notifier, even for dry-run):**
- `BN_TELEGRAM_BOT_TOKEN` - Dedicated Telegram bot token (inert placeholder for dry-run)
- `BN_TELEGRAM_CHAT_ID` - Intended recipient's private chat ID as a string (inert placeholder for dry-run)

The recipient must start the bot before live delivery. Keep real values in the existing 1Password item, injected via Kubernetes Secret into the notifier CronJob only. Never place them in YAML, Git, shell history, or the MCP Deployment. A live send requires the recipient's approval.

**Application config (alternative to CLI flags):**
- `BN_CONFIG_FILE` - Path to YAML config file
- `BN_DRY_RUN` - Set to `true` for dry-run mode
- `BN_TODAY_DATE` - Override today's date (YYYY-MM-DD)

CLI flags take precedence over the optional config, dry-run, and date environment defaults; the bot credentials are environment-only.

## Architecture

This is a Go application that scrapes bin collection schedules from council websites and sends plain-text Telegram notifications when collections are due tomorrow. It supports multiple locations with pluggable council-specific scrapers.

### Project Structure

```
cmd/notifier/
  main.go          - Entry point + Notifier struct (orchestrates the workflow)
  main_test.go     - Tests using mock scrapers and notification sender

cmd/server/
  main.go          - MCP server entry point: loads config, registers tools, runs stdio transport
  main_test.go     - Tool handler tests with mock scrapers

pkg/config/
  config.go        - Flags struct + ParseFlags() for CLI flags (-c, -x, -d)
                     Config/Location structs + LoadConfig() / LoadConfigForMCP() for YAML parsing
                     Uses stdlib flag package (not go-flags)
  config_test.go

pkg/scraper/
  scraper.go       - BinScraper interface, BinTime struct, NewScraper() registry
  bracknell.go     - BracknellScraper: headless Chrome scraper for Bracknell Forest Council
  wokingham.go     - WokinghamScraper: headless Chrome scraper for Wokingham Borough Council
  scraper_test.go

pkg/clients/
  telegramclient.go       - Telegram Bot API sender using net/http
  telegramclient_test.go

pkg/schedule/
  schedule.go      - ProjectCollections() — project collections from config rules for a date range
  schedule_test.go

pkg/cache/
  cache.go         - ScraperCache — in-memory TTL cache for scraper results, thread-safe
  cache_test.go

pkg/dateutil/
  dateutil.go      - IsDateMatching(), AsTime(), AsTimeWithMonth(), ParseWeekday(), IsOnWeek()
  dateutil_test.go

pkg/regexp/
  regexp.go        - FindNamedMatches() helper for named capture groups
  regexp_test.go
```

### Application Flow

1. `main()` calls `config.ParseFlags()` then `config.LoadConfig()` to load YAML config
2. `Notifier.Run()` loops over `cfg.Locations`, calling `processLocation()` for each
3. `processLocation()` resolves a scraper via `ScraperFactory`, scrapes bin times, compares against tomorrow's date, and sends a Telegram notification if needed
4. Messages retain their exact existing text, prefixed with the location label (e.g., "Home: Tomorrows bin collections are: Recycling"); expected-but-unscheduled collections produce separate warning messages
5. Partial failure: if one location fails, remaining locations still process; exit non-zero if any errors

### Key Interfaces (in cmd/notifier/main.go)

- `BinScraper` - `ScrapeBinTimes(postcode, address) ([]BinTime, error)`
- `Sender` - `Send(body string, dryRun bool) error`
- `ScraperFactory` - function type `func(name string) (BinScraper, error)`

### Config Structure (pkg/config)

- `Flags` - CLI flags: ConfigFile (`-c`), DryRun (`-x`), TodayDate (`-d`)
- `Config` - Locations[] from YAML; TelegramBotToken and TelegramChatID from environment; DryRun and TodayDate from CLI/environment
- `Location` - Per-location: Label, Scraper, PostCode, AddressCode, CollectionDays ([]CollectionDay)
- `CollectionDay` - Per-schedule: Day (time.Weekday), Types ([]string), EveryNWeeks (int), ReferenceDate (string)

### Adding a New Scraper

1. Create `pkg/scraper/<council>.go` implementing `BinScraper` interface
2. Add a case to the `NewScraper()` switch in `pkg/scraper/scraper.go`
3. No changes needed to `cmd/notifier/main.go`

### MCP Server (cmd/server)

The MCP server exposes bin collection data via the Model Context Protocol over stdio. It provides three tools:

- `get_collections` — Project collections from config schedule rules for a date/range (fast, no Chrome)
- `get_next_collection` — Scrape council website for confirmed next collection dates (cached 6h)
- `list_locations` — List all configured locations and their schedules

Config is loaded via `LoadConfigForMCP()` which validates locations only; the MCP server does not send notifications or need Telegram credentials.

## Key Dependencies

- `chromedp` - Headless Chrome automation for web scraping
- Go `net/http` - Telegram Bot API client over HTTPS (standard library)
- `mcp-go` - Go MCP SDK for the MCP server
- `yaml.v3` - YAML config file parsing
- `testify` - Test assertions

## GitHub Actions

- **CI** (`.github/workflows/ci.yml`) - Runs on pull requests; builds both notifier and MCP server, runs tests
- **Release** (`.github/workflows/release.yml`) - Triggers on `vX.Y.Z` tags; builds binaries for both notifier and MCP server (linux/amd64, linux/arm64, darwin/arm64), creates a GitHub release with zip artifacts, and pushes Docker images for both to ghcr.io
