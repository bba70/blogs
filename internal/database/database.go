package database

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib" // registers "pgx" driver via init()
	"github.com/pressly/goose/v3"

	"github.com/bba70/blogs/internal/config"
)

func NewPool(ctx context.Context, cfg config.DBConfig) (*pgxpool.Pool, error) {
	pool, err := pgxpool.New(ctx, cfg.DSN())
	if err != nil {
		return nil, fmt.Errorf("create connection pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}
	return pool, nil
}

// NewLocalMediaPool never migrates. Use explicit fields so special characters
// in a password cannot change the host, port or database in a URL.
func NewLocalMediaPool(ctx context.Context, cfg config.DBConfig) (*pgxpool.Pool, error) {
	invalid := fmt.Errorf("local database unavailable or media schema missing")
	if cfg.Host != "127.0.0.1" || cfg.Port < 1 || cfg.Port > 65535 {
		return nil, invalid
	}
	opts, err := pgxpool.ParseConfig("host=127.0.0.1 sslmode=disable")
	if err != nil {
		return nil, invalid
	}
	c := opts.ConnConfig
	c.Port = uint16(cfg.Port)
	c.Database, c.User, c.Password = cfg.Name, cfg.User, cfg.Password
	c.Fallbacks = nil
	pool, err := pgxpool.NewWithConfig(ctx, opts)
	if err != nil {
		return nil, invalid
	}
	var ready bool
	err = pool.QueryRow(ctx, `SELECT current_database()=$1 AND to_regclass('media_assets') IS NOT NULL
		AND to_regclass('media_references') IS NOT NULL AND to_regclass('media_purge_queue') IS NOT NULL
		AND (SELECT max(version_id) FROM goose_db_version WHERE is_applied)>=13`, cfg.Name).Scan(&ready)
	if err != nil || !ready {
		pool.Close()
		return nil, invalid
	}
	return pool, nil
}

func RunMigrations(cfg config.DBConfig) error {
	db, err := goose.OpenDBWithDriver("pgx", cfg.DSN())
	if err != nil {
		return fmt.Errorf("open db for migration: %w", err)
	}
	defer db.Close()

	if err := goose.SetDialect("postgres"); err != nil {
		return fmt.Errorf("set goose dialect: %w", err)
	}

	if err := goose.Up(db, "internal/database/migrations"); err != nil {
		return fmt.Errorf("run migrations: %w", err)
	}
	return nil
}
