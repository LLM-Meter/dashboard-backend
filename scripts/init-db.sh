#!/bin/bash
set -e

echo "Running database migrations..."

# Run schema migration
psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname "$POSTGRES_DB" -f /docker-entrypoint-initdb.d/migrations/init_schema.sql

# Run alter migrations
psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname "$POSTGRES_DB" -f /docker-entrypoint-initdb.d/migrations/alter_aggregators_add_possible_values.sql

# Run seed data
psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname "$POSTGRES_DB" -f /docker-entrypoint-initdb.d/migrations/seed_data.sql

echo "Database migrations completed successfully!"
echo "Note: River tables will be auto-migrated by the Go application on startup"

