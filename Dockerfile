FROM golang:1.21-bookworm AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /out/gopdf ./server

FROM debian:bookworm-slim
ENV DEBIAN_FRONTEND=noninteractive
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates chromium curl tini \
    && rm -rf /var/lib/apt/lists/*
WORKDIR /app
COPY --from=builder /out/gopdf /app/gopdf
COPY config/ /app/config/
COPY face/ /app/face/
COPY templates/ /app/templates/
ENV CONFIG_PATH=/app/config/docker.yaml
EXPOSE 10001
HEALTHCHECK --interval=10s --timeout=3s --start-period=15s --retries=3 \
    CMD curl --fail --silent http://127.0.0.1:10001/healthz || exit 1
ENTRYPOINT ["/usr/bin/tini", "--"]
CMD ["/app/gopdf"]
