// Package sqlitevec implements vectors.VectorStore with ncruces/go-sqlite3 and
// sqlite-vec.
//
// This package is the Gate 2 vector adapter boundary. It always enforces the
// tenant predicate inside the sqlite-vec KNN query. It is suitable for either a
// separate vectors.db or, if the Gate 2 matrix approves it, the same SQLite
// database as PocketBase.
package sqlitevec

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"sync"

	vec "github.com/asg017/sqlite-vec-go-bindings/ncruces"
	_ "github.com/ncruces/go-sqlite3/driver"

	"github.com/Aparnap2/agenrail/internal/vectors"
)

const (
	metaTable = "agenrail_vector_items"
	vecTable  = "agenrail_vector_embeddings"
)

// Store is a sqlite-vec implementation of vectors.VectorStore.
type Store struct {
	db   *sql.DB
	own  bool
	dim  int
	meta string
	vec  string
}

var _ vectors.VectorStore = (*Store)(nil)

var initMu sync.Mutex

// Open opens (or creates) the SQLite database at path and initializes the
// vector schema. The returned Store owns the database handle.
func Open(path string, dimension int) (*Store, error) {
	if err := validateDimension(dimension); err != nil {
		return nil, err
	}
	dsn, err := vectors.FileDSN(path, vectors.SQLitePragmas()...)
	if err != nil {
		return nil, fmt.Errorf("build vector sqlite DSN: %w", err)
	}
	db, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return nil, fmt.Errorf("open vector sqlite database: %w", err)
	}
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping vector sqlite database: %w", err)
	}
	store, err := NewWithDB(db, dimension)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	store.own = true
	return store, nil
}

// NewWithDB wraps an existing database/sql handle, running the sqlite-vec
// schema initialization. The caller retains ownership of db.
func NewWithDB(db *sql.DB, dimension int) (*Store, error) {
	if db == nil {
		return nil, errors.New("vector sqlite db is required")
	}
	if err := validateDimension(dimension); err != nil {
		return nil, err
	}
	store := &Store{
		db:   db,
		dim:  dimension,
		meta: metaTable,
		vec:  vecTable,
	}
	if err := store.init(context.Background()); err != nil {
		return nil, err
	}
	return store, nil
}

func validateDimension(dimension int) error {
	if dimension <= 0 {
		return fmt.Errorf("vector dimension must be positive (got %d)", dimension)
	}
	return nil
}

func (s *Store) init(ctx context.Context) error {
	initMu.Lock()
	defer initMu.Unlock()

	if _, err := s.db.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS `+s.meta+` (
			id        INTEGER PRIMARY KEY AUTOINCREMENT,
			tenant_id TEXT NOT NULL,
			item_id   TEXT NOT NULL,
			UNIQUE (tenant_id, item_id)
		)
	`); err != nil {
		return fmt.Errorf("create vector metadata table: %w", err)
	}

	ddl := fmt.Sprintf(`
		CREATE VIRTUAL TABLE IF NOT EXISTS %s USING vec0(
			embedding float[%d],
			tenant_id text,
			item_id text
		)
	`, s.vec, s.dim)
	if _, err := s.db.ExecContext(ctx, ddl); err != nil {
		return fmt.Errorf("create sqlite-vec table: %w", err)
	}
	return nil
}

// Upsert stores or replaces the embedding for itemID within tenantID.
func (s *Store) Upsert(ctx context.Context, tenantID, itemID string, values []float32) error {
	if err := validateKey(tenantID, itemID); err != nil {
		return err
	}
	if err := s.validateVector(values); err != nil {
		return err
	}
	blob, err := vec.SerializeFloat32(values)
	if err != nil {
		return fmt.Errorf("serialize embedding: %w", err)
	}

	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return fmt.Errorf("begin vector upsert: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO `+s.meta+` (tenant_id, item_id) VALUES (?, ?)
		 ON CONFLICT (tenant_id, item_id) DO NOTHING`,
		tenantID, itemID,
	); err != nil {
		return fmt.Errorf("upsert vector metadata: %w", err)
	}

	var rowID int64
	if err := tx.QueryRowContext(ctx,
		`SELECT id FROM `+s.meta+` WHERE tenant_id = ? AND item_id = ?`,
		tenantID, itemID,
	).Scan(&rowID); err != nil {
		return fmt.Errorf("lookup vector row id: %w", err)
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM `+s.vec+` WHERE rowid = ?`, rowID); err != nil {
		return fmt.Errorf("replace existing vector: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO `+s.vec+` (rowid, embedding, tenant_id, item_id) VALUES (?, ?, ?, ?)`,
		rowID, blob, tenantID, itemID,
	); err != nil {
		return fmt.Errorf("insert vector embedding: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit vector upsert: %w", err)
	}
	return nil
}

// Delete removes itemID within tenantID. It is a no-op when the item is absent.
func (s *Store) Delete(ctx context.Context, tenantID, itemID string) error {
	if err := validateKey(tenantID, itemID); err != nil {
		return err
	}

	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return fmt.Errorf("begin vector delete: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var rowID int64
	err = tx.QueryRowContext(ctx,
		`SELECT id FROM `+s.meta+` WHERE tenant_id = ? AND item_id = ?`,
		tenantID, itemID,
	).Scan(&rowID)
	if errors.Is(err, sql.ErrNoRows) {
		return tx.Commit()
	}
	if err != nil {
		return fmt.Errorf("lookup vector row id for delete: %w", err)
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM `+s.vec+` WHERE rowid = ?`, rowID); err != nil {
		return fmt.Errorf("delete vector embedding: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM `+s.meta+` WHERE id = ?`, rowID); err != nil {
		return fmt.Errorf("delete vector metadata: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit vector delete: %w", err)
	}
	return nil
}

// Search returns up to k nearest items for tenantID. The tenant predicate is
// part of the sqlite-vec KNN query, not a post-filter in Go.
func (s *Store) Search(ctx context.Context, tenantID string, query []float32, k int) ([]vectors.Match, error) {
	if tenantID == "" {
		return nil, errors.New("tenant id is required")
	}
	if k <= 0 {
		return nil, fmt.Errorf("k must be positive (got %d)", k)
	}
	if err := s.validateVector(query); err != nil {
		return nil, err
	}
	blob, err := vec.SerializeFloat32(query)
	if err != nil {
		return nil, fmt.Errorf("serialize query vector: %w", err)
	}

	rows, err := s.db.QueryContext(ctx,
		`SELECT item_id, tenant_id, distance
		 FROM `+s.vec+`
		 WHERE embedding MATCH ? AND k = ? AND tenant_id = ?
		 ORDER BY distance`,
		blob, k, tenantID,
	)
	if err != nil {
		return nil, fmt.Errorf("query vector index: %w", err)
	}
	defer rows.Close()

	var matches []vectors.Match
	for rows.Next() {
		var match vectors.Match
		if err := rows.Scan(&match.ItemID, &match.TenantID, &match.Distance); err != nil {
			return nil, fmt.Errorf("scan vector match: %w", err)
		}
		matches = append(matches, match)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate vector matches: %w", err)
	}
	return matches, nil
}

// Close closes the underlying database when Store opened it.
func (s *Store) Close() error {
	if s == nil || !s.own || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func validateKey(tenantID, itemID string) error {
	if tenantID == "" {
		return errors.New("tenant id is required")
	}
	if itemID == "" {
		return errors.New("item id is required")
	}
	return nil
}

func (s *Store) validateVector(values []float32) error {
	if len(values) != s.dim {
		return fmt.Errorf("vector dimension = %d, want %d", len(values), s.dim)
	}
	for i, value := range values {
		if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
			return fmt.Errorf("vector value at index %d must be finite", i)
		}
	}
	return nil
}
