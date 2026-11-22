# LLM Meter Dashboard Backend

A Go backend service for tracking and aggregating LLM usage costs with parallel batch processing.

## Prerequisites

- Docker and Docker Compose
- Make

## Setup Instructions

### Production Mode

Start the service:

```bash
make start
```

This will build and start the service with PostgreSQL, run migrations, seed sample data, and start the API server on `http://localhost:8080`. The seed creates a demo customer you can sign in to the dashboard with as `demo@llm-meter.dev` / `demo-password`; its dev-only API key for sending usage events is `llm_demo_key_0001` (see `docs/API_QUICKSTART.md`). `make start` requires `JWT_SECRET` (at least 32 characters) to be set; the dev compose file sets an insecure default.

Stop the service:

```bash
make stop
```

Clean everything (removes all containers, images, and volumes):

```bash
make clean
```

### Development Mode (Hot-Reload)

Start the service with automatic reloading on code changes:

```bash
make dev-docker
```

Stop the development environment:

```bash
make dev-docker-down
```

## Configuration

Environment variables can be configured in `docker-compose.yml`:

- `DB_HOST`, `DB_PORT`, `DB_USER`, `DB_PASSWORD`, `DB_NAME` - Database configuration
- `SERVER_PORT` - API server port (default: 8080)
- `MAINTENANCE_*` - Partition maintenance settings
