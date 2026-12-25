# torq — see CONTRIBUTING.md
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
DATA_DIR ?= ./.data
GOVULNCHECK_VERSION ?= v1.10.0

# Optional local settings for `make dev`, e.g. GEMINI_API_KEY=… (one KEY=value
# per line, no quotes). The file is git-ignored.
-include .env
export $(shell sed -n 's/^\([A-Za-z_][A-Za-z0-9_]*\)=.*/\1/p' .env 2>/dev/null)

.PHONY: setup generate dev dev-demo dev-api dev-web build-web build check vulncheck-binary test e2e docker clean catalog

setup:
	go mod download
	npm ci --prefix web

generate:
	sqlc generate

# Runs the Go API (:8080) and the Vite dev server (:5173, proxies /api) together.
dev:
	@trap 'kill 0' INT TERM EXIT; \
	TORQ_DATA_DIR=$(DATA_DIR) TORQ_LOG_FORMAT=text go run ./cmd/torq & \
	npm run dev --prefix web & \
	wait

# `make dev` on a throwaway data directory with the demo data, deleted on exit.
# ARGS="--vehicles 10 --years 5" adds bulk history; KEEP=1 keeps the directory.
dev-demo:
	@scripts/dev-demo.sh $(ARGS)

build-web:
	npm run build --prefix web

build: build-web
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o bin/torq ./cmd/torq

check:
	go vet ./...
	golangci-lint run ./...
	go run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) ./...
	sqlc diff
	npm run typecheck --prefix web
	npm run lint --prefix web
	npm run i18n:check --prefix web

# Scans a built binary (BIN=path) with the Go version and modules it was built
# with. CI runs it on the binary inside the image, whose Go toolchain is pinned
# in the Dockerfile and can differ from the one `make check` runs with.
vulncheck-binary:
	go run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) -mode=binary $(BIN)

test:
	go test ./...
	npm test --prefix web -- --run

# End-to-end suite: starts bin/torq on a temp data dir, or targets TORQ_E2E_URL.
e2e: build
	npm run e2e --prefix web

# Maintainers only: regenerates the embedded vehicle catalog from downloaded source
# files (see CONTRIBUTING.md). Never run by builds or CI.
#   FZ6       KBA FZ 6 workbook (.xlsx), dl-de/by-2-0
#   GOR3A     gor3a/vehicle-makes-models data/json/all.json at GOR3A_SHA, ODbL 1.0
#   RDW       directory with rdw-aggregate.csv, rdw-vans.csv and rdw-fuel.csv from
#             `go run ./cmd/catalog-sync --fetch-rdw <dir>`, Public Domain
#   RETRIEVED retrieval date of the source files (YYYY-MM-DD)
#   SV42      optional: KBA SV 4.2 converted with `pdftotext -layout` (poppler).
#             SV 4.2 is "all rights reserved"; only use it with written KBA
#             consent and set SV42_CONSENT=yes.
catalog:
	@test -n "$(FZ6)" -a -n "$(GOR3A)" -a -n "$(GOR3A_SHA)" -a -n "$(RDW)" -a -n "$(RETRIEVED)" || \
		{ echo "usage: make catalog FZ6=fz6.xlsx GOR3A=all.json GOR3A_SHA=<commit> RDW=<dir> RETRIEVED=YYYY-MM-DD [SV42=sv42.txt SV42_CONSENT=yes]"; exit 2; }
	go run ./cmd/catalog-sync --fz6-xlsx "$(FZ6)" --gor3a-json "$(GOR3A)" --gor3a-commit "$(GOR3A_SHA)" \
		--rdw-aggregate "$(RDW)/rdw-aggregate.csv" --rdw-vans "$(RDW)/rdw-vans.csv" --rdw-fuel "$(RDW)/rdw-fuel.csv" \
		--retrieved "$(RETRIEVED)" $(if $(SV42),--sv42-text "$(SV42)" --sv42-consent="$(SV42_CONSENT)") \
		--out internal/catalog/data/catalog_seed.json.gz

docker:
	docker build --build-arg VERSION=$(VERSION) -t torq:$(VERSION) -t torq:latest .

clean:
	rm -rf bin web/dist/assets web/dist/index.html web/dist/favicon.svg
