# syntax=docker/dockerfile:1
# Agenrail release image (Gate 5). Canonical build uses
# -tags no_default_driver (ADR-0006): PocketBase runs on ncruces/sqlite-vec
# and glebarez-backed stores link without a driver-name collision.
FROM golang:1.27.5-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -tags no_default_driver -trimpath -ldflags="-s -w" -o /out/agenrail ./cmd/agenrail && mkdir -p /data && touch /data/.keep

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/agenrail /agenrail
COPY --from=build --chown=65534:65534 /data /data
VOLUME ["/data"]
ENV AGENRAIL_DATA_DIR=/data
ENV AGENRAIL_LISTEN_ADDR=0.0.0.0:8090
EXPOSE 8090
ENTRYPOINT ["/agenrail", "serve"]
