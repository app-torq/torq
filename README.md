<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/torq-logo-w-title-dark.svg">
  <img alt="torq" src="docs/assets/torq-logo-w-title-light.svg" width="280">
</picture>

**The maintenance logbook and repair tracker for people who work on their own cars.**

Self-hosted · one small Docker container · your data stays on your server

[![CI](https://github.com/app-torq/torq/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/app-torq/torq/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/app-torq/torq?sort=semver&display_name=tag)](https://github.com/app-torq/torq/releases)
[![Container](https://img.shields.io/badge/container-ghcr.io-2496ED?logo=docker&logoColor=white)](https://github.com/app-torq/torq/pkgs/container/torq)
[![Go](https://img.shields.io/github/go-mod/go-version/app-torq/torq?logo=go&logoColor=white)](go.mod)
[![License: MIT](https://img.shields.io/github/license/app-torq/torq)](LICENSE)
[![Languages](https://img.shields.io/badge/i18n-English%20%7C%20Deutsch%20%7C%20Catal%C3%A0-informational)](#)
[![Demo](https://img.shields.io/badge/Demo-Available-green)](https://demo.torq-app.tech)
[![Docs](https://img.shields.io/badge/Docs-docs.torq--app.tech-blue)](https://docs.torq-app.tech)

[Quick start](#quick-start) · [Features](#features) · [On your phone](#on-your-phone) · [Configuration](#configuration) · [Documentation](https://docs.torq-app.tech) · [Demo](https://demo.torq-app.tech)

</div>

<p align="center">
  <img src="docs/assets/screenshot-vehicle.png" alt="Vehicle overview with details and odometer history" width="49%">
  <img src="docs/assets/screenshot-repairs.png" alt="Self-repair projects on a board from planned to completed" width="49%">
</p>

> [!NOTE]
> A public demo runs at **[demo.torq-app.tech](https://demo.torq-app.tech)**
> 
> The Login is Username: `demo`, Password: `password123`

torq is a free, open-source (MIT) web app for people who maintain their own vehicles: cars, vans, motorcycles, and machinery tracked by operating hours. It keeps the service logbook, service plan, DIY repair projects, spec sheet, fuel economy, condition reports, inspections, tyres and accessories of every vehicle, a searchable library of your workshop manuals and an inventory of your tools, reminds you of due maintenance by webhook or email, and creates the service history as a PDF for a buyer or a warranty claim. When you sell a vehicle, its history and documents go to the buyer in one file. A household, club or small shop can share one garage with roles, per-vehicle access, two-factor sign-in and single sign-on. It runs as one small Docker container with SQLite, offline and without any cloud service, in English, German and Catalan, with metric, US or UK units, in the browser and in the Android app.

## Features

- 🛢️ **Service logbook**: oil changes, fluids, filters, brakes. Each entry records brand, spec, quantity, part numbers and cost, and resets its reminder. Items can have names, so an oil change lists oil, filter and gasket separately. Routine services fill themselves in from the service plan or from the last entry of the same category, and tyre and brake items can be split front and rear.
- 🔧 **Self-repair projects**: a board from *Planned* to *Completed*, with OBD2 fault codes, root cause, procedure notes, torque specs, a parts list, the tools you need from your inventory and photos. A **work log** records each session with its time and photos and adds up the hours spent. Your own priorities (name, color, order) sort and filter the board and the list, and free-form tags filter it further (also from the search box: `tags:brakes,abs`).
- ⏰ **Reminders** by distance, by time or whichever comes first, re-checked with every odometer update. Work that was never done is due right away.
- 📅 **Service plan**: enter the intervals from the owner's manual once, with fluids and parts (or take them from the spec sheet in one click), and torq creates the reminders. At a glance it shows when each service was last done and how much is left until the next one.
- 📚 **Technical reference library**: workshop manuals, wiring diagrams and service bulletins as PDFs, per vehicle or for all vehicles. torq indexes every page in the background, so the search finds the page, not just the file, and highlights the matches. Limit the search to chosen documents, add captions to diagrams and bookmark pages; an optional `-ocr` image recognises text on scanned PDFs, and PDFs can be imported from Nextcloud or WebDAV.
- 📐 **Quick references and unit converter**, offline in the library: which tyre goes where when you rotate them, socket and hex key sizes by thread (metric and inch), what the markings on a tyre mean, and conversions of torque, volume, temperature, distance, pressure and power.
- 🧭 **Odometer history**: every reading with its source, an optional note and the distance since the one before, with a date filter over the whole history. Wrong readings can be corrected or deleted.
- 🧰 **Tool inventory**: locations, units (toolboxes, cabinets, shelving, pegboards) laid out like the real thing, and their drawers, shelves and bins. Tools have a category, size and standard (SAE sizes as inch fractions), brand and more, and can be marked lent out, borrowed or missing. Searching `10 mm` or `3/8` shows where each one is; repair projects link the tools they need. **QR labels** (A4 or Letter sheets) open a location, unit or drawer from any phone camera.
- ⛽ **Fuel logging** (on per vehicle): fill-ups with amount and price, full tank and missed fill-ups, economy measured only between full tanks, averages, totals and a chart, in L/100 km, km/L, mpg (US) or mpg (UK). Fill-ups update the odometer like a service entry.
- 🔍 **Condition reports & damage map**: dated reports on body and paint, interior, underbody and rust, leaks, tyres and brakes, each with a rating, notes and photos, plus a five-view vehicle outline to pin damage, rust and leaks directly on the car, van or motorcycle and link them to report findings. Findings have before and after photos and turn into a repair project in one click; tread depth and pad and disc thickness are charted over time, and any two reports can be compared side by side.
- 🛂 **Inspections** (on per vehicle) for TÜV/HU, MOT, §57a, NCT or a state inspection, with your own inspection types and intervals: date, result, defects (each can become a repair project), notes and the report as PDF or photo. The next due date drives a reminder like any other.
- ⏱️ **Hour meters** for tractors, machinery or a motorhome's generator: track operating hours next to the odometer or instead of it, with reminders by hours (e.g. every 250 h or 12 months).
- 🏍️ **Cars, vans and motorcycles**: vans work like cars and have their own outline on the damage map; motorcycles get their own spec sheet fields (final drive, sprockets, chain, fork oil, valve clearance) and service categories (chain care, valve clearance, fork oil).
- 🚗 **Vehicle catalog that works offline**: enter the HSN/TSN from the German registration certificate, or pick make → model → chassis code (W203, E46, Golf IV) → engine to fill in the technical data. Vans and motorcycles go make → model → version.
- 📋 **Spec sheet** with oil and fluid specs, capacities, lug torque and tyre pressure, filled in from the web on request, with a source link for every value. Custom entries take photos, PDFs and ZIP archives (workshop manuals, wiring diagrams).
- 🛞 **Tyre and wheel sets**: summer, winter and all-season sets with sizes, DOT codes and storage location; seasonal and per-axle swaps (front, rear, or both) with the distance each set has driven, tread depth per wheel, and a dedicated spare wheel record.
- 🔎 **Search across the garage** from `Ctrl/⌘+K`: vehicles, service entries, projects, accessories, spec sheets and library pages, with part numbers matched however they are written (`1K0 698 151` finds `1K0-698-151`). A **New** button starts a service entry, project, accessory or vehicle in one tap.
- 📥 **Import** service, repair, accessory and fuel records from LubeLogger or Hammond, or maintenance records from any CSV, with a preview before anything is saved, or restore a vehicle with its fill-ups from torq's own JSON export.
- 🏷️ **QR code and public link per vehicle**: stick a label on the vehicle that opens it in torq, or turn on a read-only link (off by default) so a workshop or a buyer can see the service history, upcoming maintenance and, if you like, completed repair projects and the vehicle photo without an account. Costs, license plate and VIN only when you include them; renew or turn it off at any time.
- 🧰 **Accessories**: record what was fitted after purchase (tow bar, lights, wheels) with dates, reading, costs, warranty, invoices and photos, per vehicle or across the garage; included in the cost report, the printed history and, if you like, the public link.
- 🪪 **Your shop's name and logo**: shown in the app, on the sign-in page, on QR labels, public vehicle pages and the history PDF, with your address and contact details on printouts.
- ⚖️ **Legal notice and privacy policy**: link your own pages (off by default); they appear on the sign-in page, at the bottom of every page and on public vehicle pages.
- 🔔 **Notifications** via webhooks to Discord, ntfy, Gotify, Home Assistant or any JSON endpoint, or by **email** through your own mail server: every user chooses due, overdue and weekly or monthly summary mails, limited to what they may see. With email set up, users with a confirmed address can reset a forgotten password themselves, and administrators can invite new users by email so they choose their own password.
- 📊 **Reports**: costs per vehicle, with or without archived ones, service vs. repair vs. fuel, cost per km, a timeline, charts of distance and operating hours over time, and JSON/CSV export.
- 📄 **History PDF** for a buyer or a warranty claim, with your shop's name and logo and the vehicle photo, as a download, by email to yourself or from a public link. It's a tagged PDF (PDF/UA-1) that screen readers can read.
- 🤝 **Sell a vehicle**: mark it as sold with date, odometer and price, and it moves to the archive with its history. The **handover package** gives the buyer one ZIP with the history PDF and the documents you choose; a buyer with torq imports the same file.
- 📱 **On your phone**: the [Android app](#on-your-phone) for odometer readings, service entries, repairs and photos at the vehicle, with the spec sheet offline; or add the web app to the home screen, no install needed.
- 👥 **Roles and permissions**: several users share one garage; administrators decide per role what may be changed (read only, add service entries but not delete them, …) whether a user sees every vehicle or only the ones assigned to them, and what they see on a vehicle: a role can hide costs, notes, attachments, VIN and license plate, or the Service Logbook, projects, reminders and reports altogether. With permission, users share their own vehicles with others themselves.
- 🔐 **Two-factor sign-in and passkeys**: authenticator apps with recovery codes, and passkeys that sign you in with a fingerprint or face, no password needed, in the browser and in the Android app. Administrators can require a second factor per role or per user.
- 🪪 **Single sign-on** with the identity provider you already run (Authentik, Keycloak, Authelia, Pocket ID or any OpenID Connect provider): users link their account or get one at their first sign-in, groups can decide the role, and password sign-in can be limited to administrators.
- 🔌 **REST API** for apps and scripts, documented in [`openapi.yaml`](openapi.yaml), [`docs/api.md`](docs/api.md) and the [API reference](https://docs.torq-app.tech/api/torq-api). Every user can create **API tokens** limited to chosen vehicles and tasks (e.g. odometer readings from Home Assistant or an OBD-II dongle), with an expiry date; signed-in devices are listed and can be signed out.
- 💾 **Backups while it runs**: `torq backup` writes a consistent archive of the database, uploads and key, on demand or on a schedule.
- 🌍 English, German and Catalan; metric, US or UK units per user (each vehicle keeps its own km or mile odometer); multiple users per garage; optional Markdown in notes (`TORQ_MARKDOWN`).

## Quick start

```bash
docker run -d --name torq -p 8080:8080 -v torq-data:/data -e TZ=Europe/Berlin \
  ghcr.io/app-torq/torq:latest
```

Open <http://localhost:8080> and create the administrator account.

> [!IMPORTANT]
> Create the administrator account right after the first start. Until it exists, anyone who can reach torq can create it.

Prefer Compose or building it yourself? `docker compose up -d` builds the image from this repository using [`docker-compose.yml`](docker-compose.yml).

> [!TIP]
> To run torq on a small VPS with automatic deployments on every push, HTTPS and your own domain via Cloudflare Tunnel, follow [`docs/deployment.md`](docs/deployment.md).

The image is a ~29 MB static binary on a distroless base. It runs as non-root, needs only the `/data` volume and typically uses well under 100 MB of RAM.

## On your phone

**Android app.** [torq mobile](https://github.com/app-torq/torq-mobile) is a native app for the work at the vehicle: update the odometer and hour meters, log services, work through a repair's parts list, add photos from the camera, read the spec sheet offline, scan torq's QR labels, and get reminders as notifications, without Google services or any server besides yours. Download the APK from [its releases](https://github.com/app-torq/torq-mobile/releases/latest) or get updates automatically with [Obtainium](https://obtainium.imranr.dev/); F-Droid is in preparation. Sign in with your username and password, or with **Settings → Devices → Pair mobile app** in the web app and the app's QR scanner. See [torq mobile](https://docs.torq-app.tech/docs/mobile/overview).

**Web app.** torq also installs from the browser, no app store needed: in Safari tap **Share → Add to Home Screen**, in Chrome **⋮ → Install app**. It then opens in its own window and starts instantly. Your data stays on your server; the phone keeps only the app itself. Details, including what needs HTTPS, are in [Using torq on your phone](https://docs.torq-app.tech/docs/notifications-and-apps/phone-app).

## Configuration

All settings are optional environment variables. The most common ones:

| Variable | Default | Purpose |
|---|---|---|
| `TZ` | `UTC` | Time zone for reminder dates and digests |
| `TORQ_BASE_URL` | *(empty)* | Public URL, e.g. `https://torq.example.com`. Enables links in notifications, passkeys, single sign-on, password reset and invitations by email and, with https, `Secure` cookies (also set for any request that arrives over HTTPS) |
| `TORQ_TRUSTED_PROXIES` | *(empty)* | CIDRs of your reverse proxy, so login throttling sees real client IPs and `X-Forwarded-Proto` is trusted |
| `TORQ_ANDROID_APK_FINGERPRINTS` | *(empty)* | SHA-256 signing certificates of other builds of the Android app (F-Droid, self-built) whose passkeys torq accepts, comma-separated. They add to the GitHub release build, which always works |
| `TORQ_MAX_UPLOAD_MB` | `25` | Per-file upload limit (JPEG, PNG, WebP, HEIC, PDF) |
| `TORQ_LIBRARY_MAX_UPLOAD_MB` | `200` | Per-file upload limit for PDFs in the reference library |
| `TORQ_OCR`, `TORQ_OCR_LANGUAGES` | `false`, `eng+deu` | Recognise text on scanned library pages; needs the `-ocr` image variant |
| `TORQ_WEBDAV_INTEGRATION`, `TORQ_WEBDAV_ENDPOINT`, `TORQ_WEBDAV_LABEL`, `TORQ_WEBDAV_CA_FILE` | `false`, *(empty)*, `Nextcloud / WebDAV`, *(empty)* | Import library PDFs from one WebDAV server; the endpoint may contain `{user}`, e.g. `https://cloud.example.com/remote.php/dav/files/{user}/`. The CA file (PEM) adds certificates to trust, for a private CA or a self-signed server |
| `TORQ_MARKDOWN` | `false` | Show notes and long text fields with basic Markdown (bold, italic, strikethrough, lists, code) |
| `TORQ_BACKUP_INTERVAL`, `TORQ_BACKUP_KEEP` | *(empty)*, `7` | Write a backup archive to `/data/backups` this often (e.g. `24h`, at least `1h`) and keep the newest 7 there |
| `TAVILY_API_KEY`, `GEMINI_API_KEY` | *(empty)* | Both together enable the optional spec-sheet auto-fill |
| `TORQ_OIDC_ISSUER`, `TORQ_OIDC_CLIENT_ID`, `TORQ_OIDC_CLIENT_SECRET` (or `TORQ_OIDC_CLIENT_SECRET_FILE`) | *(empty)* | Single sign-on with an OpenID Connect provider; needs `TORQ_BASE_URL`. Register `<TORQ_BASE_URL>/api/v1/auth/oidc/callback` as the redirect URI. More options (button label, account creation, role mapping, access for mapped groups only, `TORQ_LOCAL_SIGNIN`) are in the documentation |
| `TORQ_SMTP_HOST`, `TORQ_SMTP_PORT`, `TORQ_SMTP_SECURITY`, `TORQ_SMTP_USERNAME`, `TORQ_SMTP_PASSWORD` (or `TORQ_SMTP_PASSWORD_FILE`), `TORQ_SMTP_FROM`, `TORQ_SMTP_FROM_NAME` | *(empty)* | Set the mail server for notification emails instead of **Settings → Email server** (security `starttls` by default, or `tls`/`none`) |

The full list, including logging, cookies, the Gemini model and catalog updates, is in the documentation under [Configuration](https://docs.torq-app.tech/docs/getting-started/configuration).

Apps and scripts use the same REST API as the web app and the Android app. [docs/api.md](docs/api.md) explains sign-in with tokens and the compatibility promise; the contract is [`openapi.yaml`](openapi.yaml), browsable in the [API reference](https://docs.torq-app.tech/api/torq-api). Ready-made recipes for Home Assistant and `curl` are in [Automating torq](https://docs.torq-app.tech/docs/notifications-and-apps/automating-torq).

> [!NOTE]
> Apart from webhooks and email, which go where you point them, the spec-sheet auto-fill is the only feature that sends data to third parties: the vehicle's make, model, chassis code, year, engine and HSN/TSN go to [Tavily](https://tavily.com) and Google Gemini. It is off unless both keys are set. Both services have free tiers. See [Spec sheet auto-fill](https://docs.torq-app.tech/docs/garage/spec-sheet-auto-fill).

## Data and backups

Everything lives in the data directory (`/data` in the container): the SQLite database, uploaded photos and PDFs, `secret.key` (it encrypts the authenticator-app secrets for two-factor sign-in), automatic copies taken before each schema upgrade and backup archives. Back up the whole directory: without `secret.key`, authenticator codes stop working and users sign in with a recovery code.

> [!WARNING]
> Back up `/data` regularly. Copying it while torq is running can catch the database mid-write: stop the container first, or let torq write the backup while it runs.

```sh
docker exec torq /torq backup                              # archive in /data/backups
docker exec torq /torq backup -o - > torq-backup.tar.gz    # archive on the host
```

The archive holds the database, the uploads and `secret.key`. Archives in `/data/backups` (also the scheduled ones, see `TORQ_BACKUP_INTERVAL`) sit on the same volume: copy them elsewhere. To restore, stop torq, extract the archive into an empty data directory and start torq.

Schema migrations only move forward and run automatically at startup. More in [Data and backups](https://docs.torq-app.tech/docs/operations/data-and-backups).

## Documentation

The documentation at **[docs.torq-app.tech](https://docs.torq-app.tech)** covers installation, all settings, every feature, the Android app, notifications and webhook payloads, the API, the vehicle catalog, the spec-sheet auto-fill, backups, deployment and troubleshooting. It has a search and starts with an [overview](https://docs.torq-app.tech/docs/intro).

Notes for contributors (building, testing, the catalog tooling) are in [`CONTRIBUTING.md`](CONTRIBUTING.md).

Please follow the [code of conduct](CODE_OF_CONDUCT.md). What torq does for accessibility, and how to report a barrier, is in [`ACCESSIBILITY.md`](ACCESSIBILITY.md); security issues go through [`SECURITY.md`](SECURITY.md).

## Vehicle data & licenses

The vehicle catalog ships with torq and lookups run offline. Admins can refresh it from its sources under **Settings → About & data sources** (disable with `TORQ_CATALOG_ONLINE_UPDATES=false`). The bundled data comes from:

- **Kraftfahrt-Bundesamt (KBA), FZ 6**: "Bestand an Kraftfahrzeugen und Kraftfahrzeuganhängern nach Herstellern und Typen", stand 1 January 2024, [kba.de](https://www.kba.de/DE/Statistik/Fahrzeuge/Bestand/ListeHerstellerTypSchluesselnummern/typschluesselnummern_node.html).
  © Kraftfahrt-Bundesamt, Flensburg. Datenquelle: Kraftfahrt-Bundesamt, FZ 6, 2026-12-25; [Datenlizenz Deutschland – Namensnennung – Version 2.0](https://www.govdata.de/dl-de/by-2-0) (dl-de/by-2-0); Daten geändert (data modified by torq).
- **vehicle-makes-models**: [github.com/gor3a/vehicle-makes-models](https://github.com/gor3a/vehicle-makes-models), `data/json/all.json` at commit `ee99776470a45214bf524cdfe22e5dbf4bd67f93`, compiled from publicly available information on [autoevolution.com](https://www.autoevolution.com). Licensed under the [Open Database License (ODbL) 1.0](https://opendatacommons.org/licenses/odbl/1-0/); changes were made.
- **RDW Open Data** (motorcycles and vans): [Gekentekende_voertuigen](https://opendata.rdw.nl/Voertuigen/Open-Data-RDW-Gekentekende_voertuigen/m9d7-ebf2) and [Gekentekende_voertuigen_brandstof](https://opendata.rdw.nl/Voertuigen/Open-Data-RDW-Gekentekende_voertuigen_brandstof/8ys7-d773) of the Dutch vehicle authority RDW, Public Domain. Bron: RDW Open Data, 2026-12-25; aggregated and cleaned up by torq.

The combined catalog (`internal/catalog/data/catalog_seed.json.gz`) is a derived database distributed under the ODbL 1.0 ([full text](internal/catalog/data/LICENSE-ODbL.txt)). Sources, retrieval dates and every transformation are documented in [`NOTICE.md`](internal/catalog/data/NOTICE.md). The same attributions appear in the app under **Settings → About & data sources**.

## Development

```bash
make setup   # go mod download + npm ci
make dev     # Go API on :8080 + Vite on :5173
make check   # vet, golangci-lint, govulncheck, sqlc diff, tsc, eslint, i18n check (after make build-web)
make test    # go test + vitest
make e2e     # Playwright suite against bin/torq
```

Requirements: Go 1.26+, Node.js 22, golangci-lint v2, and sqlc (only after editing `internal/store/queries`). More in [`CONTRIBUTING.md`](CONTRIBUTING.md).

Contributions are welcome, from bug reports to corrections of the chassis-code table (`internal/catalog/catalogsync/chassis.txt`).

## License

The torq source code is licensed under the [MIT License](LICENSE). The bundled vehicle catalog is licensed separately under the ODbL 1.0 (see above). History PDFs use subsets of the **Noto Sans** font by the Noto Project Authors, licensed under the [SIL Open Font License 1.1](internal/pdf/fonts/OFL.txt) ([notice](internal/pdf/fonts/NOTICE.md)).
