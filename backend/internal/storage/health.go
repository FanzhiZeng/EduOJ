package storage

import (
	"context"
	"database/sql"
	"errors"
	"os"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/redis/go-redis/v9"
)

// Health uses the same credentials as the API to check both data services.
type Health struct {
	db    *sql.DB
	cache *redis.Client
}

func OpenHealth() (*Health, error) {
	dsn, address := os.Getenv("EDUOJ_DATABASE_URL"), os.Getenv("EDUOJ_REDIS_ADDR")
	if dsn == "" && address == "" {
		return nil, nil // Local M0 development.
	}
	password := os.Getenv("EDUOJ_REDIS_PASSWORD")
	if dsn == "" || address == "" || password == "" {
		return nil, errors.New("incomplete EduOJ data service configuration")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, errors.New("invalid PostgreSQL configuration")
	}
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(2)
	return &Health{db: db, cache: redis.NewClient(&redis.Options{
		Addr: address, Password: password, PoolSize: 4, MaxRetries: -1, ContextTimeoutEnabled: true,
	})}, nil
}

func (h *Health) Check(ctx context.Context) error {
	if h == nil {
		return nil
	}
	if err := h.db.PingContext(ctx); err != nil {
		return errors.New("PostgreSQL unavailable")
	}
	if err := h.cache.Ping(ctx).Err(); err != nil {
		return errors.New("Redis unavailable")
	}
	return nil
}

func (h *Health) Close() {
	if h != nil {
		h.cache.Close()
		h.db.Close()
	}
}

// Database and Cache expose the authenticated clients to application services.
func (h *Health) Database() *sql.DB    { return h.db }
func (h *Health) Cache() *redis.Client { return h.cache }
