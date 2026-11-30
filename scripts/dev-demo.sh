#!/bin/sh
# Runs `make dev` against a throwaway data directory filled with the demo data
# (user demo / password123) and deletes the directory again on exit.
#
#   scripts/dev-demo.sh                      demo data only
#   scripts/dev-demo.sh --vehicles 10 --years 5   plus bulk history
#
# Set KEEP=1 to keep the data directory for a later look. TORQ_BASE_URL, used
# for links in emails and notifications, defaults to the Vite dev server; a
# value in .env takes precedence.
set -eu
cd "$(dirname "$0")/.."
export TORQ_BASE_URL="${TORQ_BASE_URL:-http://localhost:5173}"

tmp=$(mktemp -d "${TMPDIR:-/tmp}/torq-demo.XXXXXX")
cleanup() {
	if [ "${KEEP:-}" = 1 ]; then
		echo "kept demo data in $tmp"
	else
		rm -rf "$tmp"
		echo "removed demo data"
	fi
}
trap cleanup EXIT
trap 'exit 130' INT TERM

go build -o "$tmp/torq" ./cmd/torq
TORQ_ENABLE_SEED=true TORQ_DATA_DIR="$tmp/data" "$tmp/torq" seed-demo
if [ $# -gt 0 ]; then
	TORQ_ENABLE_SEED=true TORQ_DATA_DIR="$tmp/data" "$tmp/torq" seed-demo "$@"
fi

echo "log in at http://localhost:5173 as demo / password123 (Ctrl+C stops and wipes)"
make dev DATA_DIR="$tmp/data" || true
