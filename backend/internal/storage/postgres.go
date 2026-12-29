package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/lib/pq"
)

// Postgres stores files as rows of one table, created on start when missing.
type Postgres struct {
	db *sql.DB
}

const (
	pingTimeout = 10 * time.Second
	maxConns    = 10
)

// The "C" collation orders keys by their bytes, as the other providers do,
// and lets the primary key serve prefix searches. IF NOT EXISTS alone fails
// when several servers start at once, so they take turns: the statements run
// as one transaction, which holds the lock until the table is there.
const createTable = `SELECT pg_advisory_xact_lock(hashtext('tinypdf_files'));
CREATE TABLE IF NOT EXISTS tinypdf_files (
	key        text COLLATE "C" PRIMARY KEY,
	data       bytea NOT NULL,
	updated_at timestamptz NOT NULL DEFAULT now()
)`

// OpenPostgres connects to databaseURL (postgres://...) and prepares the table.
// Its errors never quote the URL, which holds the password.
func OpenPostgres(ctx context.Context, databaseURL string) (*Postgres, error) {
	connector, err := pq.NewConnector(databaseURL)
	if err != nil {
		return nil, errors.New("storage: DATABASE_URL is not a valid postgres:// URL")
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(maxConns)
	db.SetMaxIdleConns(maxConns / 2)
	db.SetConnMaxIdleTime(5 * time.Minute)

	ctx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("storage: cannot reach Postgres: %w", err)
	}
	if _, err := db.ExecContext(ctx, createTable); err != nil {
		db.Close()
		return nil, fmt.Errorf("storage: cannot create the files table: %w", err)
	}
	return &Postgres{db: db}, nil
}

// Close releases the connections.
func (p *Postgres) Close() error { return p.db.Close() }

func (p *Postgres) Name() string { return "postgres" }

// likePrefix is the LIKE pattern for keys starting with prefix, taken literally.
func likePrefix(prefix string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(prefix) + "%"
}

func (p *Postgres) List(ctx context.Context, prefix string) ([]Object, error) {
	rows, err := p.db.QueryContext(ctx,
		`SELECT key, octet_length(data), updated_at FROM tinypdf_files WHERE key LIKE $1 ORDER BY key`,
		likePrefix(prefix))
	if err != nil {
		return nil, fmt.Errorf("storage: list: %w", err)
	}
	defer rows.Close()
	out := []Object{}
	for rows.Next() {
		var o Object
		if err := rows.Scan(&o.Key, &o.Size, &o.Updated); err != nil {
			return nil, fmt.Errorf("storage: list: %w", err)
		}
		out = append(out, o)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("storage: list: %w", err)
	}
	return out, nil
}

func (p *Postgres) Get(ctx context.Context, key string) ([]byte, error) {
	var data []byte
	err := p.db.QueryRowContext(ctx, `SELECT data FROM tinypdf_files WHERE key = $1`, key).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("storage: get: %w", err)
	}
	return data, nil
}

func (p *Postgres) Put(ctx context.Context, key string, data []byte) error {
	if data == nil {
		data = []byte{} // nil would be sent as NULL
	}
	_, err := p.db.ExecContext(ctx,
		`INSERT INTO tinypdf_files (key, data) VALUES ($1, $2)
		ON CONFLICT (key) DO UPDATE SET data = excluded.data, updated_at = now()`,
		key, data)
	if err != nil {
		return fmt.Errorf("storage: put: %w", err)
	}
	return nil
}

func (p *Postgres) Delete(ctx context.Context, key string) error {
	res, err := p.db.ExecContext(ctx, `DELETE FROM tinypdf_files WHERE key = $1`, key)
	if err != nil {
		return fmt.Errorf("storage: delete: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("storage: delete: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
