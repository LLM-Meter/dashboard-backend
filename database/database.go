package database

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/LLM-Meter/dashboard-backend/config"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	dbInstance *Database
	once       sync.Once
)

type Database struct {
	Pool *pgxpool.Pool
}

func GetDatabase() *Database {
	once.Do(func() {
		dbInstance = &Database{}
	})
	return dbInstance
}

func (db *Database) Connect(ctx context.Context, cfg *config.DatabaseConfig) error {
	poolConfig, err := pgxpool.ParseConfig(cfg.GetDSN())
	if err != nil {
		return fmt.Errorf("unable to parse database config: %w", err)
	}

	poolConfig.MaxConns = int32(cfg.MaxConns)
	poolConfig.MinConns = int32(cfg.MinConns)
	poolConfig.MaxConnLifetime = time.Duration(cfg.MaxConnLifetime) * time.Second
	poolConfig.MaxConnIdleTime = time.Duration(cfg.MaxConnIdleTime) * time.Second

	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		return fmt.Errorf("unable to create connection pool: %w", err)
	}

	if err := pool.Ping(ctx); err != nil {
		return fmt.Errorf("unable to ping database: %w", err)
	}

	db.Pool = pool
	return nil
}

func (db *Database) Close() {
	if db.Pool != nil {
		db.Pool.Close()
	}
}

func (db *Database) Health(ctx context.Context) error {
	if db.Pool == nil {
		return fmt.Errorf("database connection not initialized")
	}
	return db.Pool.Ping(ctx)
}
