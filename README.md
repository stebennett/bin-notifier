# Bin Notifier

A Go application that scrapes bin collection schedules from council websites and sends plain-text Telegram notifications when collections are due tomorrow. Supports multiple locations with pluggable council scrapers. Also includes an MCP server for interactive bin collection queries from LLM agents.

## Features

- **Multi-location support** — configure multiple addresses in a single YAML config file
- **Pluggable council scrapers** — extensible scraper interface with a registry for adding new councils
- Scrapes bin collection dates using headless Chrome automation
- Sends notifications for upcoming collections to a private Telegram chat
- Supports multiple bin types (General Waste, Recycling, Food, Garden)
- Alerts on regular collection days even when no collections are scheduled
- Partial failure handling — continues processing remaining locations if one fails
- Messages prefixed with location label for easy identification
- Dry-run mode for testing without calling the Telegram API
- Configurable date override for testing
- **MCP server** — expose bin collection data to LLM agents via the Model Context Protocol

## Prerequisites

- Go 1.27 or later
- Google Chrome or Chromium (for headless scraping)
- A dedicated Telegram bot and a private chat with the recipient (the recipient must start the bot first)

## Installation

### From Source

```bash
git clone https://github.com/stebennett/bin-notifier.git
cd bin-notifier
go build -o bin-notifier ./cmd/notifier
go build -o bin-notifier-mcp ./cmd/server
```

### From Releases

Download pre-built binaries from the [GitHub Releases](https://github.com/stebennett/bin-notifier/releases) page. Available for:
- Linux (amd64, arm64)
- macOS (arm64)

Both the notifier (`bin-notifier-*`) and MCP server (`bin-notifier-mcp-*`) binaries are included in each release.

### Docker

Multi-architecture Docker images are available on GitHub Container Registry:

```bash
docker pull ghcr.io/stebennett/bin-notifier:latest
```

## Configuration

### YAML Config File

Bin Notifier uses a YAML configuration file to define one or more locations to monitor. Bot credentials and destination are **not** read from YAML; supply them via notifier-only environment variables. Create a `config.yaml` file:

```yaml
locations:
  - label: "Home"
    scraper: "bracknell"
    postcode: "RG12 1AB"
    address_code: "123456"
    collection_days:
      - day: "Tuesday"
        types: ["Recycling", "General Waste"]
      - day: "Friday"
        every_n_weeks: 2
        reference_date: "2026-01-02"
        types: ["Garden Waste"]

  - label: "Office"
    scraper: "wokingham"
    postcode: "RG45 6EF"
    address_code: "120033"
    collection_days:
      - day: "Friday"
        types: ["Household waste", "Food waste"]
      - day: "Friday"
        every_n_weeks: 2
        reference_date: "2026-02-27"
        types: ["Recycling"]
```

#### Location fields

| Field | Required | Description |
|-------|----------|-------------|
| `label` | Yes | A human-readable name for the location (used in notifications and logs) |
| `scraper` | Yes | Which council scraper to use (see available scrapers below) |
| `postcode` | Yes | The postcode to look up on the council website |
| `address_code` | Yes | The address code from the council website |
| `collection_days` | Yes | List of collection day schedules (see below) |

#### Collection day schedule fields

| Field | Required | Description |
|-------|----------|-------------|
| `day` | Yes | Day of the week (e.g. `Monday`, `Tuesday`, ..., `Sunday`) |
| `types` | Yes | List of refuse types collected on this day (e.g. `["Recycling", "General Waste"]`) |
| `every_n_weeks` | No | Collection frequency in weeks (default: `1` for weekly) |
| `reference_date` | When `every_n_weeks > 1` | A known collection date (`YYYY-MM-DD`) used to calculate which weeks are "on". Must fall on the same weekday as `day`. |

#### Available scrapers

| Scraper | Council | Status |
|---------|---------|--------|
| `bracknell` | Bracknell Forest Council | Implemented |
| `wokingham` | Wokingham Borough Council | Implemented |

### Finding Your Address Code

**Bracknell Forest Council:**
1. Visit the [Bracknell Forest Council bin collection page](https://www.bracknell-forest.gov.uk/bins-and-recycling/bin-collection-days)
2. Enter your postcode and select your address
3. The address code appears in the URL or can be found in the page source

**Wokingham Borough Council:**
1. Visit the [Wokingham bin collection page](https://www.wokingham.gov.uk/rubbish-and-recycling/waste-collection/find-your-bin-collection-day)
2. Enter your postcode and click "Find Address"
3. Inspect the address dropdown — each option's `value` attribute is the UPRN (e.g. `120033`). Use this as your `address_code`.

### CLI Flags

| Flag | Short | Env Var | Required | Description |
|------|-------|---------|----------|-------------|
| `--config` | `-c` | `BN_CONFIG_FILE` | Yes | Path to the YAML config file |
| `--dryrun` | `-x` | `BN_DRY_RUN` | No | Run without calling the Telegram API (for testing) |
| `--todaydate` | `-d` | `BN_TODAY_DATE` | No | Override today's date (format: YYYY-MM-DD) |

### Environment Variables

| Variable | Required | Description |
|----------|----------|-------------|
| `BN_TELEGRAM_BOT_TOKEN` | Notifier only | Bot token from Telegram; required even for dry runs (use an inert placeholder) |
| `BN_TELEGRAM_CHAT_ID` | Notifier only | Private recipient chat ID as a string; required even for dry runs (use an inert placeholder) |
| `BN_CONFIG_FILE` | No | Path to config file (alternative to `-c` flag) |
| `BN_DRY_RUN` | No | Set to `true` to preview messages without calling the Telegram API |
| `BN_TODAY_DATE` | No | Override today's date (format: YYYY-MM-DD) |

CLI flags take precedence over their optional environment defaults. The bot token and chat ID are **env-only** and mandatory for notifier startup; the MCP server does not need them. Create and start a dedicated bot with the private recipient before sending. Keep the token and chat ID in the existing 1Password item, injected as Kubernetes Secrets into the **notifier CronJob only**; do not commit them to YAML or expose them to the MCP Deployment. A live test message requires the recipient's approval.

## Usage

### Basic Usage

After providing `BN_TELEGRAM_BOT_TOKEN` and `BN_TELEGRAM_CHAT_ID` from your secret manager (do not put real values in shell history), run:

```bash
./bin-notifier -c config.yaml
# From a source checkout, the wrapper accepts the same flags and env vars:
./run_notifier.sh -c config.yaml
```

### Dry Run Mode

Test the scraping and preview intended messages without calling the Telegram API. Inert placeholders satisfy normal startup validation:
```bash
BN_TELEGRAM_BOT_TOKEN=dummy-bot-token BN_TELEGRAM_CHAT_ID=dummy-chat-id \
  ./bin-notifier -c config.yaml -x
```

### Override Today's Date

Preview a specific scenario without calling the Telegram API. Use inert credentials for the dry run:

```bash
BN_TELEGRAM_BOT_TOKEN=dummy-bot-token BN_TELEGRAM_CHAT_ID=dummy-chat-id \
  ./bin-notifier -c config.yaml -d "2026-01-15" -x
```

### Docker

Run with Docker by mounting your config file and passing through securely provisioned environment variables (already set in the host environment):

```bash
docker run --rm \
  -e BN_TELEGRAM_BOT_TOKEN \
  -e BN_TELEGRAM_CHAT_ID \
  -v /path/to/config.yaml:/config.yaml:ro \
  ghcr.io/stebennett/bin-notifier:latest \
  -c /config.yaml
```

Dry-run with Docker:

```bash
docker run --rm \
  -e BN_TELEGRAM_BOT_TOKEN=dummy-bot-token \
  -e BN_TELEGRAM_CHAT_ID=dummy-chat-id \
  -v /path/to/config.yaml:/config.yaml:ro \
  ghcr.io/stebennett/bin-notifier:latest \
  -c /config.yaml -x
```

Use an image version that actually contains the Telegram sender when deploying; an older published `:latest` image may still expect the previous transport. The dry-run examples do not authorize a live send.

Build locally:

```bash
docker build -t bin-notifier .
```

## MCP Server

The MCP server exposes bin collection data via the [Model Context Protocol](https://modelcontextprotocol.io/) over stdio, allowing LLM agents to query collection schedules interactively.

### MCP Tools

| Tool | Description |
|------|-------------|
| `get_collections` | Get projected bin collections for a date or range (`today`, `tomorrow`, `this_week`, `next_week`). Uses config schedule rules — fast, no Chrome needed. |
| `get_next_collection` | Get the next confirmed collection date by scraping the council website. Results cached for 6 hours. Requires Chrome. |
| `list_locations` | List all configured locations with their scrapers and collection day schedules. |

The MCP server only needs the `locations` section of the config file. It does not send notifications and must not receive the Telegram bot token or chat ID.

### Running the MCP Server

From a binary:

```bash
./bin-notifier-mcp -c config.yaml
```

### MCP Server with Docker

Multi-architecture Docker images for the MCP server are available on GitHub Container Registry:

```bash
docker pull ghcr.io/stebennett/bin-notifier-mcp:latest
```

Run with Docker (MCP uses stdio, so `-i` is required to attach stdin):

```bash
docker run -i --rm \
  -v /path/to/config.yaml:/config.yaml:ro \
  ghcr.io/stebennett/bin-notifier-mcp:latest \
  -c /config.yaml
```

Build locally:

```bash
docker build -f Dockerfile.mcp -t bin-notifier-mcp .
```

### Configuring with Claude Desktop

Add the following to your Claude Desktop config (`~/Library/Application Support/Claude/claude_desktop_config.json` on macOS):

Using a local binary:

```json
{
  "mcpServers": {
    "bin-notifier": {
      "command": "/path/to/bin-notifier-mcp",
      "args": ["-c", "/path/to/config.yaml"]
    }
  }
}
```

Using Docker:

```json
{
  "mcpServers": {
    "bin-notifier": {
      "command": "docker",
      "args": [
        "run", "-i", "--rm",
        "-v", "/path/to/config.yaml:/config.yaml:ro",
        "ghcr.io/stebennett/bin-notifier-mcp:latest",
        "-c", "/config.yaml"
      ]
    }
  }
}
```

Restart Claude Desktop after updating the config, then ask questions like "What bins are collected tomorrow?" or "When is the next recycling collection?"

### Scheduling with Cron

Run daily at 6 PM to notify about tomorrow's collections (provision the two Telegram environment variables securely for the cron process; do not embed credentials in the crontab):

```bash
0 18 * * * /path/to/bin-notifier -c /path/to/config.yaml
```

## Architecture

```
bin-notifier/
├── cmd/
│   ├── notifier/          # Telegram notifier entry point
│   │   ├── main.go        # CLI setup, Notifier orchestration
│   │   └── main_test.go   # Integration tests
│   └── server/            # MCP server entry point
│       ├── main.go        # Config loading, tool registration, stdio transport
│       └── main_test.go   # Tool handler tests with mock scrapers
├── pkg/
│   ├── cache/             # Scraper result caching
│   │   ├── cache.go       # In-memory TTL cache, thread-safe
│   │   └── cache_test.go
│   ├── clients/           # External service clients
│   │   ├── telegramclient.go
│   │   └── telegramclient_test.go
│   ├── config/            # Configuration loading
│   │   ├── config.go      # YAML config + CLI flag parsing
│   │   └── config_test.go
│   ├── dateutil/          # Date utilities
│   │   ├── dateutil.go    # Date matching and weekday parsing
│   │   └── dateutil_test.go
│   ├── regexp/            # Regex utilities
│   │   ├── regexp.go
│   │   └── regexp_test.go
│   ├── schedule/          # Collection schedule projection
│   │   ├── schedule.go    # ProjectCollections() for date range queries
│   │   └── schedule_test.go
│   └── scraper/           # Web scraping logic
│       ├── scraper.go     # BinScraper interface + registry
│       ├── scraper_test.go
│       ├── bracknell.go   # Bracknell Forest Council scraper
│       └── wokingham.go   # Wokingham Borough Council scraper
└── .github/workflows/     # CI/CD pipelines
    ├── ci.yml             # Build and test on PRs
    └── release.yml        # Release automation
```

### Application Flow

1. **Configuration** — Parse CLI flags, load locations from YAML, and read notifier-only Telegram credentials from the environment
2. **Location loop** — For each configured location:
   1. Look up the scraper by name from the registry
   2. Use headless Chrome to navigate the council website and extract collection dates
   3. Compare scraped dates against tomorrow's date
3. **Notification** — Send one plain-text Telegram message for the scraped collections due tomorrow, or a separate warning for each matching collection-day schedule when none are due
4. **Partial Failure** — If one location fails, processing continues for remaining locations; exits non-zero if any location had errors

## Development

### Building

```bash
go build -o bin-notifier ./cmd/notifier
go build -o bin-notifier-mcp ./cmd/server
```

### Running Tests

```bash
# Run all tests
go test ./...

# Run with verbose output
go test -v ./...

# Run specific package tests
go test ./pkg/scraper/

# Run specific test
go test -run TestParseNextCollectionTime ./pkg/scraper/

# Run with coverage
go test -cover ./...
```

### Key Dependencies

| Package | Purpose |
|---------|---------|
| [chromedp](https://github.com/chromedp/chromedp) | Headless Chrome automation |
| Go `net/http` | Telegram Bot API sender over HTTPS |
| [mcp-go](https://github.com/mark3labs/mcp-go) | Go MCP SDK for the MCP server |
| [yaml.v3](https://gopkg.in/yaml.v3) | YAML config file parsing |
| [testify](https://github.com/stretchr/testify) | Test assertions |

## CI/CD

### Continuous Integration

Pull requests automatically trigger:
- Build verification (both notifier and MCP server)
- Test suite execution

### Releases

To create a release, push a semantic version tag:

```bash
git tag v1.0.0
git push origin v1.0.0
```

This triggers automated builds for all supported platforms (notifier and MCP server binaries), creates a GitHub release with downloadable zip archives, and pushes Docker images for both to GitHub Container Registry (`ghcr.io/stebennett/bin-notifier` and `ghcr.io/stebennett/bin-notifier-mcp`).

## License

See [LICENSE](LICENSE) for details.
