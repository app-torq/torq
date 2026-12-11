# syntax=docker/dockerfile:1
# torq: one static binary with the SPA embedded, one /data volume (research R20).

# Build stages run on the build machine's architecture and cross-compile, so
# multi-arch images build without slow emulation.
FROM --platform=$BUILDPLATFORM node:22-alpine@sha256:1314fb30ec37592d5845e5a160d522c0e680972aa534549940b8d73bde88481a AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.27-alpine@sha256:70bd7ddea8b6cbe5d6943cde279d6b67feb10cc924fb9100d1d8757c1575b280 AS build
ARG VERSION=dev
ARG TARGETOS
ARG TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY web/embed.go ./web/embed.go
COPY --from=web /src/web/dist ./web/dist
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/torq ./cmd/torq \
 && mkdir -p /out/data

# Optional OCR variant (`docker build --target ocr`, published as :X.Y.Z-ocr):
# the same binary on Debian slim with tesseract (eng, deu) and poppler-utils
# for pdftoppm. OCR stays off until the administrator sets TORQ_OCR=true.
# BuildKit builds this stage only when it is targeted, and the default image
# must remain the last stage so that `docker build .` produces it.
FROM debian:bookworm-slim@sha256:e67eeead736ff7bbe258ef088bff683635c561b1fcfefad0806c1df4ab49ce0e AS ocr
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates poppler-utils tesseract-ocr tesseract-ocr-eng tesseract-ocr-deu \
 && rm -rf /var/lib/apt/lists/* \
 && groupadd -g 65532 nonroot \
 && useradd -u 65532 -g 65532 -M -d /nonexistent -s /usr/sbin/nologin nonroot
COPY --from=build /out/torq /torq
COPY --from=build --chown=65532:65532 /out/data /data
LABEL org.opencontainers.image.description="torq with OCR tools (tesseract eng+deu, poppler-utils); set TORQ_OCR=true to enable OCR"
ENV TORQ_DATA_DIR=/data
VOLUME /data
EXPOSE 8080
USER 65532:65532
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 CMD ["/torq", "healthcheck"]
ENTRYPOINT ["/torq"]

# Default image. Keep this the last stage.
FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
COPY --from=build /out/torq /torq
COPY --from=build --chown=nonroot:nonroot /out/data /data
ENV TORQ_DATA_DIR=/data
VOLUME /data
EXPOSE 8080
USER nonroot
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 CMD ["/torq", "healthcheck"]
ENTRYPOINT ["/torq"]
