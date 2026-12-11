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
#
# The reference library's optional features are on (#170):
# - OCR (TORQ_OCR) needs pdftoppm and tesseract on PATH
#   (brew install poppler tesseract tesseract-lang); torq warns and runs
#   without OCR otherwise. TORQ_OCR_LANGUAGES defaults to the installed ones
#   among eng and deu.
# - WebDAV import defaults to a local OpenCloud at
#   https://localhost:9200/remote.php/webdav/ (label "OpenCloud"); override
#   TORQ_WEBDAV_ENDPOINT / TORQ_WEBDAV_LABEL, or set TORQ_WEBDAV_INTEGRATION=false.
#   For an https endpoint on localhost the script trusts the certificate the
#   server presents (development only); set TORQ_WEBDAV_CA_FILE to use your own.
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

# OCR: on when the tools are there, with the languages tesseract has.
export TORQ_OCR="${TORQ_OCR:-true}"
if [ -z "${TORQ_OCR_LANGUAGES:-}" ] && command -v tesseract >/dev/null 2>&1; then
	langs=$(tesseract --list-langs 2>/dev/null | grep -Ex 'eng|deu' | paste -sd+ - || true)
	if [ -n "$langs" ]; then export TORQ_OCR_LANGUAGES="$langs"; fi
fi
for tool in pdftoppm tesseract; do
	command -v "$tool" >/dev/null 2>&1 ||
		echo "note: $tool is missing, so OCR stays off (brew install poppler tesseract tesseract-lang)"
done

# WebDAV import from a local OpenCloud by default.
export TORQ_WEBDAV_INTEGRATION="${TORQ_WEBDAV_INTEGRATION:-true}"
export TORQ_WEBDAV_ENDPOINT="${TORQ_WEBDAV_ENDPOINT:-https://localhost:9200/remote.php/webdav/}"
export TORQ_WEBDAV_LABEL="${TORQ_WEBDAV_LABEL:-OpenCloud}"
if [ "$TORQ_WEBDAV_INTEGRATION" = true ] && [ -z "${TORQ_WEBDAV_CA_FILE:-}" ]; then
	hostport=$(printf '%s' "$TORQ_WEBDAV_ENDPOINT" | sed -nE 's#^https://(localhost|127\.0\.0\.1)(:[0-9]+)?/.*#\1\2#p')
	if [ -n "$hostport" ]; then
		case $hostport in *:*) ;; *) hostport="$hostport:443" ;; esac
		# Development only: trust whatever certificate the local server shows.
		if echo | openssl s_client -connect "$hostport" -servername "${hostport%%:*}" 2>/dev/null |
			openssl x509 -outform PEM >"$tmp/webdav-ca.pem" 2>/dev/null; then
			export TORQ_WEBDAV_CA_FILE="$tmp/webdav-ca.pem"
		else
			echo "note: no WebDAV server answers at $hostport, imports will fail until it runs"
		fi
	fi
fi

go build -o "$tmp/torq" ./cmd/torq
TORQ_ENABLE_SEED=true TORQ_DATA_DIR="$tmp/data" "$tmp/torq" seed-demo
if [ $# -gt 0 ]; then
	TORQ_ENABLE_SEED=true TORQ_DATA_DIR="$tmp/data" "$tmp/torq" seed-demo "$@"
fi

echo "log in at http://localhost:5173 as demo / password123 (Ctrl+C stops and wipes)"
if [ "$TORQ_WEBDAV_INTEGRATION" = true ]; then
	echo "WebDAV: $TORQ_WEBDAV_ENDPOINT, store credentials under Settings → Sign-in & security"
fi
make dev DATA_DIR="$tmp/data" || true
