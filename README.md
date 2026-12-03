# go-pdf

HTTP service for exporting HTML pages to PDF with Chromium. DOCX export is also available.

## Requirements

For the recommended Docker setup:

- Docker Engine 20.10+ with Docker Compose v2;
- 2 CPU cores and 2 GB RAM available to Docker;
- about 2 GB free disk space for the first image build;
- TCP port `10001` available on the host.

For local development: Go 1.21+, Chromium (`chromium`, `chromium-browser`, or Google Chrome), and `make`.

## Quick Start: Docker

Clone the repository and run one command from its root:

```bash
git clone https://github.com/TOsmanov/go-pdf.git
cd go-pdf
docker compose up --build
```

No configuration files, external accounts, or internal services are required. The first build downloads Chromium and can take several minutes. The service is ready after a log message similar to:

```text
server-1  | ... msg="starting server" address=":10001"
```

Service address: <http://127.0.0.1:10001>. The optional web form is at <http://127.0.0.1:10001/face>.

Check health in another terminal:

```bash
curl http://127.0.0.1:10001/healthz
```

Expected response:

```json
{"status":"ok"}
```

Generate a PDF from the built-in example page:

```bash
curl --fail --show-error \
  --request POST http://127.0.0.1:10001/pdf \
  --header 'Content-Type: application/json' \
  --data '{"urls":["http://127.0.0.1:10001/example"],"selector":"body","title-selector":"h1"}' \
  --output result.pdf
```

A successful response starts with `%PDF-` and is saved as `result.pdf`.

Logs are printed to the foreground by `docker compose up`. For a background start and separate log viewing:

```bash
make start
make logs
```

Stop and remove containers and networks:

```bash
docker compose down
# or
make stop
```

Full local cleanup, including anonymous volumes:

```bash
make clean
```

Only files you explicitly create, such as `result.pdf`, remain on the host. Browser profiles are temporary directories inside containers and are removed after each request.

## Quick Start: development

With Go and Chromium installed:

```bash
make quickstart
```

The server listens on <http://127.0.0.1:10001> and writes logs to stdout. Use the same health check and PDF example as above. Stop it with `Ctrl+C`.

Run `make help` to see all commands:

```text
make quickstart    local development server
make start         Docker build and background start
make stop          stop and remove containers/networks
make clean         full local Docker cleanup
make unit          unit tests
make integration   Linux process lifecycle tests in Docker
make lint          golangci-lint
make docker-build  production image build
```

## HTTP API

- `POST /pdf` — generate PDF from the JSON `urls` list;
- `POST /docx` — generate DOCX;
- `GET /healthz` — health check;
- `GET /example` — safe built-in HTML example;
- `GET /face` — optional web form when enabled in configuration.

The default public Docker configuration is `config/docker.yaml`. It is copied into the image and selected automatically. Production deployments can mount or build in another configuration and set `CONFIG_PATH`.

Chromium runs for the lifetime of one PDF request. Each source page and the merge operation use isolated browser contexts. Request cancellation and `chrome-timeout` stop browser work and clean up temporary profiles.

## Tests and process lifecycle verification

Unit tests:

```bash
make unit
```

The integration test builds and starts the real server in an isolated Docker container. It covers sequential and concurrent generation, generation timeout, client cancellation, a targeted Chromium crash, `SIGTERM`/`SIGINT` shutdown, and restart. It checks `/proc` for remaining browser, orphan, and zombie/defunct processes and checks temporary profiles before and after:

```bash
make integration
```

The process check is intentionally enabled only inside the isolated test container (`GOPDF_PROCESS_TEST=1`), so it neither inspects unrelated desktop browsers nor terminates processes by name.

Other development commands:

```bash
make lint
make docker-build
```

## CLI

Build the command-line converter:

```bash
go build -o gopdf_cli ./cmd
./gopdf_cli -url https://example.com -selector body -output result
```

The output is written to `result.pdf` by default.

## Troubleshooting

**Chromium does not start.** Check `docker compose logs server` for the browser startup error. Rebuild without an old image layer if necessary: `docker compose build --no-cache server`. Local development requires Chromium on `PATH`; the Docker image already contains it.

**The container runs out of memory or PDF generation is killed.** Allow at least 2 GB RAM in Docker Desktop or the container runtime. Lower `limit` to `1` in `config/docker.yaml`, or increase the Compose `mem_limit`. Chromium is started with `disable-dev-shm-usage`, so a small Docker `/dev/shm` does not require a host mount.

**The port is already occupied.** Change the host side of the Compose port mapping, for example `"10002:10001"`, and use `http://127.0.0.1:10002` in the commands. URLs inside the PDF request must remain reachable from the container.

**A custom page cannot be downloaded.** Its URL must be reachable from the service container, not only from your host browser. The service first sends a `HEAD` request and then opens the page in Chromium. Check the URL, TLS certificate, container DNS, and `trusted-hosts`/`https-only` policy when using a custom production configuration.

**The service does not stop immediately.** It first cancels active browser work and waits up to `shutdownTimeout` for HTTP handlers. Compose allows 20 seconds before forcing container termination. `tini` runs as PID 1 and reaps adopted Chromium descendants; no periodic process cleanup is used.
