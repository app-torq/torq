# Deploying torq to a VPS

Pushes to `main` run CI checks only (lint, tests, container and e2e suite) and open or update a **Release PR**
via `release-please`. Merging the Release PR creates a **draft** GitHub Release; after approval in the
protected `release` environment, `stage-release` builds and attests the multi-arch image from the merged commit
and stages `ghcr.io/<owner>/torq:<version>` (and `:sha-<commit>`). You push the signed release tag; publishing
the GitHub Release promotes `:<version>` to `:latest` and rolls it out on your server:

```
git push (main) ─▶ CI: lint, tests, container + e2e checks
                    └▶ release-please: opens/updates Release PR

merge Release PR ─▶ release-please: draft GitHub Release vX.Y.Z (no tag yet, no new Release PR in this run)
                    └▶ stage-release (env: release, needs approval): multi-arch image :<version> + :sha-<commit>
                       from the merged commit, build provenance attestation, openapi.yaml on the draft

push signed tag vX.Y.Z on the merged commit (right after the merge)

publish release ─▶ promote-latest: tags :<version> as :latest
                    └▶ deploy (env: production): SSH to the VPS → docker compose pull && up -d → wait until healthy

browser ─▶ https://torq.<your-domain> ─▶ Cloudflare ─▶ tunnel (cloudflared on the VPS) ─▶ torq
```

Images report their version from the release tag (for example `v1.29.0`); the image tags themselves have no
`v` (`:1.29.0`). Release candidate tags
(`v1.29.0-rc.1`) publish and attest `:<version>` and `:preview` for testing, but never `:latest`, and
nothing is deployed.

Every release also has an opt-in OCR variant built, pushed and attested from the same commit, tagged with an
`-ocr` suffix (`:<version>-ocr`, `:sha-<commit>-ocr`, `:latest-ocr`, `:preview-ocr`). The deployment
always rolls out the default image; see [OCR image variant](#ocr-image-variant).

The VPS never builds anything and needs no open web ports. Cloudflare Tunnel connects outward, so only SSH
is reachable from the internet. Images are pinned to the commit they were built from, so rolling back is
one command (see [Rolling back](#rolling-back)).

## 1. Create the server

Any small Linux VPS with Docker works. torq uses about 30 MB of RAM (up to ~200 MB during an online
catalog update) and a few hundred MB of disk.

**Recommended:** Hetzner Cloud **CAX11** (2 ARM vCPU, 4 GB RAM, 40 GB disk, about €4/month), in
Falkenstein or Nuremberg (data stays in the EU). The image is built for both `arm64` and `amd64`, so an
x86 plan such as CX22 works too.

- Image: **Ubuntu 24.04**, with your personal SSH key.
- Enable **Backups** (about 20% of the server price). They are daily snapshots of the whole disk, which
  includes the torq database and uploads.
- Firewall: allow **inbound TCP 22 only**. Ports 80/443 are not needed.

## 2. Prepare the server

As `root` on the VPS:

```sh
apt update && apt upgrade -y
apt install -y unattended-upgrades          # automatic security updates
curl -fsSL https://get.docker.com | sh      # Docker Engine + Compose plugin

# Account that GitHub Actions deploys with. Membership in the docker group is
# root-equivalent, so its key is only stored as a GitHub secret.
adduser --disabled-password --gecos "" deploy
usermod -aG docker deploy
install -d -m 700 -o deploy -g deploy /home/deploy/.ssh
install -d -o deploy -g deploy /opt/torq
```

On your own machine, create a key pair used only for deployments and authorize it:

```sh
ssh-keygen -t ed25519 -N "" -C "torq deploy" -f torq-deploy
ssh root@<server-ip> "cat >> /home/deploy/.ssh/authorized_keys && chown deploy:deploy /home/deploy/.ssh/authorized_keys && chmod 600 /home/deploy/.ssh/authorized_keys" < torq-deploy.pub
```

## 3. Create the Cloudflare Tunnel

Your domain must use Cloudflare DNS (free plan).

1. Cloudflare dashboard → **Zero Trust** → **Networks** → **Tunnels** → **Create a tunnel** →
   *Cloudflared* → name it `torq`.
2. Copy the **token** shown in the install command (the long string after `--token`). You don't need to
   run the install command; the compose file starts cloudflared.
3. **Public hostname**: subdomain `torq`, your domain, service type **HTTP**, URL **`torq:8080`**.

Optional: put **Zero Trust → Access → Applications** in front of the hostname (free for up to 50 users) to
require an e-mail one-time PIN before anyone even reaches the torq login page.

## 4. Configure torq on the server

Copy the template and fill in your URL and the tunnel token:

```sh
scp deploy/env.example deploy@<server-ip>:/opt/torq/torq.env
ssh deploy@<server-ip> "chmod 600 /opt/torq/torq.env && nano /opt/torq/torq.env"
```

`torq.env` holds every setting from the README's *Configuration* table. It stays on the server; deployments
only replace `docker-compose.yml` and `.env` (the pinned image) next to it.

## 5. Connect GitHub

In the repository: **Settings → Secrets and variables → Actions**.

For VPS deployments:

| Kind | Name | Value |
|---|---|---|
| Variable | `DEPLOY_HOST` | Server IP or host name. Deployments stay off until this is set. |
| Variable | `DEPLOY_USER` | `deploy` (the default when unset) |
| Secret | `DEPLOY_SSH_KEY` | Contents of the private key file `torq-deploy` |
| Secret | `DEPLOY_KNOWN_HOSTS` | Output of `ssh-keyscan -t ed25519 <server-ip>` |

Optional variable and secret for `release-please` (if unset, the workflow falls back to `GITHUB_TOKEN`):

| Kind | Name | Value |
|---|---|---|
| Variable | `RELEASE_PLEASE_APP_ID` | GitHub App ID used by `release-please` |
| Secret | `RELEASE_PLEASE_APP_PRIVATE_KEY` | Private key for that GitHub App |

Check the `ssh-keyscan` fingerprint against the one in your provider's console (or `ssh-keygen -lf
/etc/ssh/ssh_host_ed25519_key.pub` on the server). Then delete the private key file from your machine.

Staging and deployment use two GitHub environments:

- **release**: gates `stage-release` when a Release PR is merged. Add required reviewers under
  **Settings → Environments → release**; without them the job runs right away. Limit it to the `main` branch.
- **production**: gates `deploy` when a release is published (GitHub creates it on the first run; add required
  reviewers under **Settings → Environments → production** if you want to approve each rollout).

The VPS pulls the image with the workflow's short-lived token and logs out afterwards, so the image can
stay private and no registry credential is stored on the server.

## 6. Releasing

1. Merge the Release PR (`chore(main): release X.Y.Z`). release-please creates a draft GitHub Release. In
   that run it skips the Release PR step, because the new release has no tag yet.
2. Right away, sign and push the release tag on the merged Release PR commit:

   ```sh
   git fetch origin && git tag -s vX.Y.Z -m vX.Y.Z origin/main && git push origin vX.Y.Z
   ```

   Check that `origin/main` is still the Release PR commit, or tag that commit's hash. Pushing a release tag
   (without `-rc.`) starts no workflow. release-please finds the latest release by its tag: until the tag
   exists, a push to `main` (a Dependabot merge, say) would build the next Release PR from the previous
   release and repeat the changes that were just released. If that happens, close that PR; the next push
   to `main` opens a correct one. Without your tag, publishing would make GitHub create an unsigned one.
3. Approve the `release` environment in GitHub Actions and wait for `stage-release` to push `:<version>`.
4. Edit the draft's notes and publish it. `release.yml` promotes `:<version>` to `:latest`, attaches
   `openapi.yaml` and deploys.

Squash merges take the pull request title as the commit subject, so the Conventional Commit prefix in the
title (`feat:`, `fix:`) is what release-please sees. A merged commit without a prefix doesn't count towards
a release; add a `BEGIN_COMMIT_OVERRIDE` … `END_COMMIT_OVERRIDE` block with the right message to the merged
pull request's description and rerun the release-please workflow.

## 7. First deployment

Merge a Release PR and publish the resulting GitHub Release, as above. When the **deploy** job is green, open
`https://torq.<your-domain>` and create the first administrator account. Do this right away: until an
admin exists, anyone who reaches the URL can create it.

## Day to day

```sh
ssh deploy@<server-ip>
cd /opt/torq
docker compose ps                 # status and health
docker compose logs -f torq       # application logs
docker compose restart torq
```

### Rolling back

Every image is tagged with its commit. To run an earlier one:

```sh
cd /opt/torq
echo "TORQ_IMAGE=ghcr.io/<owner>/torq:sha-<commit>" > .env
docker compose up -d
```

Schema migrations only move forward. Before each upgrade, torq copies the database to
`/data/backups/`. If an older version refuses a newer database, restore the copy taken before the upgrade
(or a Hetzner backup).

### Backups

- Hetzner **Backups** keep 7 daily disk snapshots. Restoring the server restores torq.
- For an extra copy, download a backup archive now and then. torq writes it while it runs, with a
  consistent database snapshot, the uploads and `secret.key`:
  `ssh deploy@<server-ip> "cd /opt/torq && docker compose exec -T torq /torq backup -o -" > torq-backup.tar.gz`
- To restore, stop torq, extract the archive into the emptied data volume and start torq again.

### Verifying image provenance

Release and preview images include SLSA build provenance attestations stored in GHCR. Verify an image
before pulling or deploying it with the GitHub CLI:

```sh
gh attestation verify oci://ghcr.io/app-torq/torq:<version> --owner app-torq
```

The OCR variant carries its own attestation: verify `torq:<version>-ocr` the same way.

## OCR image variant

The default image is distroless and has no OCR tools. Scanned manuals in the reference library (pages
without a text layer) can only be searched with the OCR variant: the same `/torq` binary on Debian slim
with `tesseract` and `pdftoppm` (poppler-utils). It is still one container with the same `/data` volume, runs
as the same non-root user (uid/gid 65532) and keeps every other feature, so you can switch between the two
images on the same data volume.

| Tag | Content |
|---|---|
| `:<version>-ocr` | release `<version>` |
| `:latest-ocr` | latest stable release |
| `:sha-<commit>-ocr` | release built from `<commit>` |
| `:preview-ocr` | latest release candidate |

OCR stays off until you turn it on. Use the `-ocr` image and set `TORQ_OCR=true`:

```yaml
services:
  torq:
    image: ghcr.io/app-torq/torq:X.Y.Z-ocr
    environment:
      TORQ_OCR: "true"
      # TORQ_OCR_LANGUAGES: eng+deu   # tesseract language codes joined by +
    volumes:
      - torq-data:/data
```

At start, torq checks that `pdftoppm` and `tesseract` are on `PATH`. If `TORQ_OCR=true` is set on the
default image, it logs the warning `OCR is enabled (TORQ_OCR) but pdftoppm/tesseract are missing` once and
runs without OCR.

The `deploy` job above always rolls out the default image (it writes `TORQ_IMAGE` to `/opt/torq/.env` on
each release). Run the variant on a server you update yourself, or change the deployment to append `-ocr`.

**Languages.** The image ships English (`eng`) and German (`deu`) only. For other languages, build a derived
image and keep the non-root user:

```dockerfile
FROM ghcr.io/app-torq/torq:X.Y.Z-ocr
USER root
RUN apt-get update \
 && apt-get install -y --no-install-recommends tesseract-ocr-fra \
 && rm -rf /var/lib/apt/lists/*
USER 65532:65532
```

Then set `TORQ_OCR_LANGUAGES=eng+deu+fra`.

**Resources.** The image is considerably larger than the default one (Debian slim plus tesseract and its
language data). OCR runs in the background, one page at a time, and limits tesseract to one thread
(`OMP_THREAD_LIMIT=1`), so it uses about one CPU core while it works through newly added scans. Each page
is rendered at 300 dpi into a temporary file under `/data/tmp` and removed afterwards; a page gets up to two
minutes per tool.
