// Package gate2 contains the isolated Gate 2 SQLite/vector-store experiment
// harness and its matrix tests.
//
// PROTOTYPE/EXPERIMENT ONLY: nothing in this package is wired into the
// production cmd/agenrail or internal/app driver path. It exists solely to
// gather reproducible evidence for ADR-0002.
package gate2

import (
	"database/sql"
	"fmt"

	// Register the ncruces sqlite-vec WASM build and the database/sql driver.
	_ "github.com/asg017/sqlite-vec-go-bindings/ncruces"
	_ "github.com/ncruces/go-sqlite3/driver"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Aparnap2/agenrail/internal/migrations"
	"github.com/Aparnap2/agenrail/internal/vectors"
)

// Config configures the experimental PocketBase application.
type Config struct {
	DataDir          string
	DataMaxOpenConns int
	DataMaxIdleConns int
	AuxMaxOpenConns  int
	AuxMaxIdleConns  int
}

// DefaultConfig returns the PocketBase configuration intended to ship when
// same-DB ncruces is approved: only the data directory and DBConnect are
// overridden, so PocketBase applies its own pool defaults (120/15 data,
// 20/3 auxiliary connections). Pool-churn tests opt into smaller limits.
func DefaultConfig(dataDir string) Config {
	return Config{DataDir: dataDir}
}

// Connect opens the experimental PocketBase database using ncruces/go-sqlite3
// with the exact Gate 2 PRAGMAs and a properly encoded file: DSN.
func Connect(dbPath string) (*dbx.DB, error) {
	dsn, err := vectors.FileDSN(dbPath, vectors.SQLitePragmas()...)
	if err != nil {
		return nil, fmt.Errorf("build sqlite DSN: %w", err)
	}
	return dbx.Open("sqlite3", dsn)
}

// NewApp bootstraps PocketBase with the experimental ncruces driver and runs
// both system and app migrations. The caller must call ClearBootstrap when done.
func NewApp(cfg Config) (*pocketbase.PocketBase, error) {
	if cfg.DataDir == "" {
		return nil, fmt.Errorf("data dir is required")
	}
	migrations.Register()

	pb := pocketbase.NewWithConfig(pocketbase.Config{
		DefaultDataDir:   cfg.DataDir,
		HideStartBanner:  true,
		DBConnect:        Connect,
		DataMaxOpenConns: cfg.DataMaxOpenConns,
		DataMaxIdleConns: cfg.DataMaxIdleConns,
		AuxMaxOpenConns:  cfg.AuxMaxOpenConns,
		AuxMaxIdleConns:  cfg.AuxMaxIdleConns,
	})
	if err := pb.Bootstrap(); err != nil {
		return nil, fmt.Errorf("bootstrap experimental PocketBase: %w", err)
	}
	if err := pb.RunAllMigrations(); err != nil {
		_ = pb.ClearBootstrap()
		return nil, fmt.Errorf("run experimental migrations: %w", err)
	}
	return pb, nil
}

// SQLDB extracts the underlying *sql.DB from a PocketBase dbx builder.
func SQLDB(builder dbx.Builder) (*sql.DB, error) {
	db, ok := builder.(*dbx.DB)
	if !ok {
		return nil, fmt.Errorf("dbx builder %T is not a *dbx.DB (transaction handles are not supported)", builder)
	}
	return db.DB(), nil
}

// DataConcurrentDB returns the pooled concurrent data.db handle.
func DataConcurrentDB(app core.App) (*sql.DB, error) {
	return SQLDB(app.ConcurrentDB())
}

// DataNonconcurrentDB returns the single-connection data.db handle.
func DataNonconcurrentDB(app core.App) (*sql.DB, error) {
	return SQLDB(app.NonconcurrentDB())
}

// AuxConcurrentDB returns the pooled concurrent auxiliary.db handle.
func AuxConcurrentDB(app core.App) (*sql.DB, error) {
	return SQLDB(app.AuxConcurrentDB())
}

// AuxNonconcurrentDB returns the single-connection auxiliary.db handle.
func AuxNonconcurrentDB(app core.App) (*sql.DB, error) {
	return SQLDB(app.AuxNonconcurrentDB())
}
