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

This will build and start the service with PostgreSQL, run migrations, seed sample data, and start the API server on `http://localhost:8080`. The seed creates a demo customer whose dev-only API key is `llm_demo_key_0001` (see `docs/API_QUICKSTART.md`).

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
