// Package postgres implements scoped lifecycle persistence using native pgx sessions.
package postgres

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/ports"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

// Migrate explicitly applies the embedded Up migrations. Run it before processing.
func Migrate(ctx context.Context, dsn string) error {
	cfg, err := parseConfig(dsn)
	if err != nil {
		return err
	}
	files, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		return err
	}
	db := stdlib.OpenDB(*cfg, stdlib.OptionAfterConnect(func(ctx context.Context, conn *pgx.Conn) error {
		_, _, err := pinSchema(ctx, conn)
		return err
	}))
	defer db.Close()
	db.SetMaxOpenConns(1)
	provider, err := goose.NewProvider(goose.DialectPostgres, db, files, goose.WithDisableGlobalRegistry(true))
	if err != nil {
		return fmt.Errorf("initialize lifecycle migrations: %w", err)
	}
	if _, err := provider.Up(ctx); err != nil {
		return databaseError("apply lifecycle migrations", err)
	}
	return nil
}

// Session owns one direct pgx connection and its session advisory lock.
// A closed or lost session cannot reconnect. Use one workflow goroutine per session.
type Session struct {
	conn  *pgx.Conn
	scope ports.Scope
}

var _ ports.Mutations = (*Session)(nil)

func (s *Session) Scope() ports.Scope { return s.scope }

// Acquire holds the mutator lock until Close or connection loss.
func Acquire(ctx context.Context, dsn string, scope ports.Scope) (*Session, error) {
	conn, err := openConnection(ctx, dsn, scope)
	if err != nil {
		return nil, err
	}
	if err := lockScope(ctx, conn, scope); err != nil {
		closeConnection(conn)
		return nil, err
	}
	return &Session{conn: conn, scope: scope}, nil
}

func lockScope(ctx context.Context, conn *pgx.Conn, scope ports.Scope) error {
	database, schema, err := pinSchema(ctx, conn)
	if err != nil {
		return err
	}

	// Length and ordering are unambiguous even when a scope contains separators.
	namespace, err := json.Marshal([]string{"customer-lifecycle", database, schema, scope.SourceAccount, scope.TargetAccount})
	if err != nil {
		return err
	}
	digest := sha256.Sum256(namespace)
	key := int64(binary.BigEndian.Uint64(digest[:8]))
	var held bool
	if err := conn.QueryRow(ctx, "SELECT pg_try_advisory_lock($1)", key).Scan(&held); err != nil {
		return databaseError("acquire lifecycle mutator lock", err)
	}
	if !held {
		return ports.ErrConcurrentMutator
	}
	return nil
}

func pinSchema(ctx context.Context, conn *pgx.Conn) (string, string, error) {
	var database, schema string
	err := conn.QueryRow(ctx, "SELECT current_database(), current_schema()").Scan(&database, &schema)
	if err != nil {
		return "", "", databaseError("resolve PostgreSQL schema", err)
	}
	// Keep migrations and queries aligned with the schema used by the lock.
	var searchPath string
	err = conn.QueryRow(ctx, "SELECT set_config('search_path', quote_ident($1), false)", schema).Scan(&searchPath)
	if err != nil {
		return "", "", databaseError("pin PostgreSQL schema", err)
	}
	return database, schema, nil
}

func (s *Session) Close(ctx context.Context) error {
	if s.conn.IsClosed() {
		return nil
	}
	// Finish the normal lock handoff before closing the dedicated connection.
	// A lost connection still releases its locks when PostgreSQL detects it.
	_, unlockErr := s.conn.Exec(ctx, "SELECT pg_advisory_unlock_all()")
	closeErr := s.conn.Close(ctx)
	return databaseError("close PostgreSQL session", errors.Join(unlockErr, closeErr))
}

func (s *Session) CheckSession(ctx context.Context) error {
	if s.conn.IsClosed() {
		return ports.ErrSessionLost
	}
	if err := s.conn.Ping(ctx); err != nil {
		// Stop using a session whose liveness could not be confirmed.
		closeConnection(s.conn)
		return ports.ErrSessionLost
	}
	return nil
}

func (s *Session) transaction(ctx context.Context, name string, apply func(pgx.Tx) error) error {
	if s.conn.IsClosed() {
		return ports.ErrSessionLost
	}
	tx, err := s.conn.Begin(ctx)
	if err != nil {
		return s.sessionError(name, err)
	}
	defer func() {
		// Give a canceled caller's transaction a bounded chance to roll back.
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = tx.Rollback(cleanup)
	}()
	if err := apply(tx); err != nil {
		return s.sessionError(name, err)
	}
	return s.sessionError(name, tx.Commit(ctx))
}

func (s *Session) sessionError(operation string, err error) error {
	if err != nil && s.conn.IsClosed() {
		return ports.ErrSessionLost
	}
	return databaseError(operation, err)
}

func openConnection(ctx context.Context, dsn string, scope ports.Scope) (*pgx.Conn, error) {
	if !scope.Valid() {
		return nil, ports.ErrScope
	}
	cfg, err := parseConfig(dsn)
	if err != nil {
		return nil, err
	}
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return nil, databaseError("connect to PostgreSQL", err)
	}
	return conn, nil
}

func parseConfig(dsn string) (*pgx.ConnConfig, error) {
	if strings.TrimSpace(dsn) == "" {
		return nil, errors.New("PostgreSQL connection configuration is required")
	}
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		// A malformed connection string can appear in the driver's parse error.
		return nil, errors.New("invalid PostgreSQL connection configuration")
	}
	return cfg, nil
}

func closeConnection(conn *pgx.Conn) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = conn.Close(ctx)
}

func databaseError(operation string, err error) error {
	if err == nil {
		return nil
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		// Driver detail can include private identity values.
		return fmt.Errorf("%s (PostgreSQL SQLSTATE %s)", operation, pgErr.Code)
	}
	var connectErr *pgconn.ConnectError
	if errors.As(err, &connectErr) {
		return fmt.Errorf("%s: unable to open connection", operation)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return ports.ErrNotFound
	}
	return fmt.Errorf("%s: %w", operation, err)
}

type rowQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}
