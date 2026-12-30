# Minimal Docker packaging for Runyx. Build from the repo root:
#   docker build -f scripts/package/Dockerfile -t runyx .
#
# Not built or tested in this session's sandbox (no Docker daemon
# available) — see docs/BLOCKED.md and docs/MANUAL_TESTS.md.
FROM golang:1.24-bookworm@sha256:1a6d4452c65dea36aac2e2d606b01b4a029ec90cc1ae53890540ce6173ea77ac AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /out/runyx ./cmd/runyx

FROM debian:bookworm-slim@sha256:e67eeead736ff7bbe258ef088bff683635c561b1fcfefad0806c1df4ab49ce0e
RUN apt-get update && apt-get install -y --no-install-recommends \
      ca-certificates tesseract-ocr tesseract-ocr-fra ffmpeg git \
    && rm -rf /var/lib/apt/lists/*
COPY --from=build /out/runyx /usr/local/bin/runyx

# Inside the container the daemon must bind 0.0.0.0 to be reachable
# through a published port. Publish it on the host's loopback only:
#   docker run -p 127.0.0.1:11535:11535 -v runyx-data:/data runyx
RUN mkdir -p /etc/runyx-config/runyx /data \
    && printf 'listen_addr = "0.0.0.0:11535"\nmodels_dir = "/data/runyx/models"\nbackends_dir = "/data/runyx/backends"\ndata_dir = "/data/runyx"\n' \
       > /etc/runyx-config/runyx/config.toml \
    && chown 10001:10001 /data
ENV HOME=/data XDG_CONFIG_HOME=/etc/runyx-config XDG_DATA_HOME=/data
VOLUME ["/data"]
USER 10001:10001
EXPOSE 11535
ENTRYPOINT ["runyx", "serve"]
