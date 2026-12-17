# Contributing to torq

Issues and pull requests are welcome, in English or German. Please follow the [code of conduct](CODE_OF_CONDUCT.md), report security issues privately as described in [`SECURITY.md`](SECURITY.md), and open or find an issue before larger changes so we can agree on the approach first. The issue forms and the pull request template ask for what's needed; for the web app, also see the checklist in [`ACCESSIBILITY.md`](ACCESSIBILITY.md#for-contributors).

torq is a Go backend (`net/http`, SQLite via `modernc.org/sqlite`, queries generated with sqlc) with a React + TypeScript frontend (Vite, Tailwind CSS, TanStack Query), embedded into a single binary.

## Requirements

- **Go** 1.26+
- **Node.js** 22
- **golangci-lint** v2
- **sqlc** *(only after editing `internal/store/queries`)*

## Commands

```bash
make setup     # go mod download + npm ci
make dev       # Go API on :8080 (data in ./.data) + Vite on :5173 (proxies /api)
make check     # go vet, golangci-lint, govulncheck, sqlc diff, tsc, eslint, i18n key and error-code check
make test      # go test + vitest
make e2e       # builds bin/torq and runs the Playwright suite against it (run the whole suite)
make build     # bin/torq with the frontend embedded
make docker    # production image
make vulncheck-binary BIN=<file>  # govulncheck on a built binary (CI scans the one in the image)
make generate  # sqlc generate
```

Local settings for `make dev`, such as the auto-fill keys, go into a `.env` file in the repository root; copy [`.env.example`](.env.example). `make check` needs `make build-web` first, because the binary embeds `web/dist`.

> [!NOTE]
> The Makefile exports `.env` to every target. The e2e test server always runs with the auto-fill keys empty, so `make e2e` behaves the same with or without them in `.env`.

## Demo data

```bash
make build
TORQ_ENABLE_SEED=true TORQ_DATA_DIR=./.data ./bin/torq seed-demo
```

This creates the user `demo` / `password123` (as long as the instance has no users yet), a car with a year of history, and showcase vehicles for the newer features: a JDM car in cm³ and PS, a US car in miles, a tractor tracked by hours, a motorcycle with its spec sheet, and projects with priorities and tags. `--vehicles 10 --years 5` adds bulk data.

`make dev-demo` does the same on a throwaway data directory, runs `make dev` against it and deletes it when you stop it with Ctrl+C. Pass bulk options as `ARGS="--vehicles 10 --years 5"`, and set `KEEP=1` to keep the data. `TORQ_BASE_URL` defaults to `http://localhost:5173`, so links in invitation and password reset emails open the dev server.

## Layout

| Path | Contents |
|---|---|
| `cmd/torq` | Server entry point, `healthcheck` and `seed-demo` commands |
| `cmd/catalog-sync` | Maintainer tool that builds the bundled vehicle catalog |
| `internal/httpapi` | HTTP handlers, routing, middleware |
| `internal/store` | sqlc-generated queries (`queries/*.sql` is the source) |
| `internal/db/migrations` | Forward-only SQL migrations, applied at startup |
| `internal/catalog` | Vehicle catalog import and lookups; `catalogsync` builds it, `chassis.txt` maps chassis codes, `motorcycles.txt` corrects motorcycle names |
| `internal/specfill` | Spec sheet auto-fill (Tavily + Gemini) |
| `internal/notify` | Webhooks, presets and digests |
| `web/src` | Frontend; translations in `web/src/i18n/locales/{en,de,ca}` |
| `web/e2e` | Playwright end-to-end tests |
| `openapi.yaml` | The API contract, checked against the server by the Go tests |

## Conventions

- Pull request titles merged to `main` use [Conventional Commit](https://www.conventionalcommits.org/) prefixes (`feat:`, `fix:`, `chore:`, `docs:`, etc.) so release automation can compute the next version and changelog. Pull requests are squash-merged with the title as the commit subject.
- Every user-facing string goes through i18n, in English, German and Catalan. `make check` fails on missing keys.
- Schema changes need a new migration; migrations never change after release.
- Values are stored and sent in metric units. Convert only where a value is shown or typed: `web/src/lib/units.ts` and `format.ts` in the web app (a vehicle's distances use its `odometer_unit`), `i18n.Locale.Distance` for webhook text. See [Units and formats](https://docs.torq-app.tech/docs/garage/units-and-formats).
- The API is additive within `/api/v1`: change `openapi.yaml` with the handler, and raise `APIVersion` and `info.version` in a release that adds something. See [`docs/api.md`](docs/api.md).

## Translations

torq ships in English (`en`, the reference), German (`de`) and Catalan (`ca`). Translations live in two places, and both need every key:

| Where | What it translates |
|---|---|
| `web/src/i18n/locales/<lang>/*.json` | The web app: one file per area (`common`, `vehicles`, `errors`, ...), same file names and keys as `en` |
| `internal/i18n/<lang>.json` | Server-side text: webhook and email text, PDF reports, built-in service categories, units |

**Improving a translation.** Edit the value in the `<lang>` files and leave the keys alone. Keep placeholders (`{{name}}` in the web app, `{name}` on the server) and tags such as `<strong>` exactly as in English, and keep plural pairs (`key_one` / `key_other`; add other forms your language needs). Run `make dev-demo`, switch the language under Preferences → Language and look at your change in the UI. `make check` fails on missing or extra keys and on error codes without a translation.

**Adding a language** (say `fr`). Start by copying the English files, then translate them and wire the language in:

1. Copy `web/src/i18n/locales/en/` to `web/src/i18n/locales/fr/` and `internal/i18n/en.json` to `internal/i18n/fr.json`, and translate the values. The web app picks up new locale folders by itself.
2. `internal/i18n/i18n.go`: add `fr.json` to the `//go:embed` line and `"fr"` to the language list in `init`. The checks of the user's language (`internal/auth/users.go`, `invitations.go`, `oidcusers.go`, and `lang` in `internal/httpapi/historypdf.go`) compare against `"en"`, `"de"` and `"ca"`: add `"fr"` there too.
3. Add a migration that rebuilds `users` with `'fr'` in the `locale` check, like `internal/db/migrations/00051_catalan_locale.sql`. SQLite can't change a `CHECK` in place, and migrations never change after release.
4. `web/src/lib/types.ts`: add `'fr'` to `Locale`. Add an option to the language lists in `web/src/features/settings/PreferencesPage.tsx` and `InviteUserDialog.tsx`, and add the language's own name under `preferences.languages` in **every** locale's `settings.json`. The browser-language detection in `SetupPage.tsx`, `SharePage.tsx` and `OfflineScreen.tsx` needs `fr` as well.
5. `internal/httpapi/shares.go` (`shareLang`): map `Accept-Language: fr` to `"fr"`, so public vehicle pages use it.
6. `internal/auth/roles.go`: add the names of the built-in roles (`builtinNames`).
7. `web/scripts/check-i18n.ts`: add the language to the locales it compares.
8. Mention the language in `README.md` and the places in the docs that list the languages.

Then run `make check` and `make test`, and open the app in the new language once. Catalog names (makes, models, engines) exist only in English and German; other languages see English there. A native speaker should review a new language before it is merged, so please say in the pull request whether one has.

## Updating the bundled catalog

Maintainers rebuild `internal/catalog/data/catalog_seed.json.gz` from downloaded source files. The RDW motorcycle data is a query result rather than a file, so it's downloaded in a separate step; the build itself stays offline:

```bash
go run ./cmd/catalog-sync --fetch-rdw ./rdw    # writes rdw-aggregate.csv and rdw-fuel.csv
make catalog FZ6=fz6_2024.xlsx GOR3A=all.json GOR3A_SHA=<commit> RDW=./rdw RETRIEVED=YYYY-MM-DD
```

The report lists how many generations got a chassis code per make, the top motorcycle models of the main makes, and motorcycle names that look like type codes. Before adding a correction to `motorcycles.txt`, check the register: only merge names that share a type approval, or a code with its registered full name. Update [`NOTICE.md`](internal/catalog/data/NOTICE.md) and the README with the new retrieval date and commit.

## Documentation

User and operator documentation lives at [docs.torq-app.tech](https://docs.torq-app.tech), built from the separate [torq-wiki](https://github.com/app-torq/torq-wiki) repository. A change that users or operators notice (a feature, a setting, a changed screen) also needs an update there, merged no later than the release that ships it. Developer documentation, such as this file, [`docs/api.md`](docs/api.md) and [`docs/deployment.md`](docs/deployment.md), stays in this repository.

## Release announcements

Feature releases (`v1.x.0`), and patch releases that fix a security issue, are also announced on the [torq blog](https://docs.torq-app.tech/blog), which has RSS and Atom feeds. The post goes into the same torq-wiki pull request as the docs for the release and is merged right after the release is published. It sums up the highlights with links to their docs pages; the GitHub release notes stay the full changelog and link to the post. The details are in the torq-wiki [README](https://github.com/app-torq/torq-wiki#blog).
