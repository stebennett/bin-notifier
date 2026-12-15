#!/usr/bin/env bash
set -euo pipefail

# Wrapper for the notifier CLI. Pass -c config.yaml or set BN_CONFIG_FILE;
# BN_TELEGRAM_BOT_TOKEN and BN_TELEGRAM_CHAT_ID must come from the environment.
cd "$(dirname "$0")"
exec go run ./cmd/notifier "$@"
