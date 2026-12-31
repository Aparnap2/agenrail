package migrations_test

import (
	"io"
	"log/slog"
	"testing"

	"github.com/Aparnap2/agenrail/internal/app"
	"github.com/Aparnap2/agenrail/internal/config"
	"github.com/Aparnap2/agenrail/internal/migrations"
	"github.com/pocketbase/pocketbase/core"
)

func TestMigrationRollbackAndReapply(t *testing.T) {
	cfg := config.Config{
		DataDir:    t.TempDir(),
		ListenAddr: "127.0.0.1:0",
		LogLevel:   "info",
	}
	a, err := app.New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatalf("app.New() error = %v", err)
	}
	defer func() {
		if err := a.Close(); err != nil {
			t.Errorf("Close() error = %v", err)
		}
	}()

	pb := a.PocketBase()
	runner := core.NewMigrationsRunner(pb, core.AppMigrations)

	reverted, err := runner.Down(1)
	if err != nil {
		t.Fatalf("Down(1) error = %v", err)
	}
	if len(reverted) != 1 || reverted[0] != migrations.InitialFile {
		t.Fatalf("reverted = %v, want [%s]", reverted, migrations.InitialFile)
	}

	var count int
	if err := pb.DB().NewQuery(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='agenrail_meta'`).Row(&count); err != nil {
		t.Fatalf("query sqlite_master after down: %v", err)
	}
	if count != 0 {
		t.Fatalf("agenrail_meta still exists after down (count=%d)", count)
	}

	applied, err := runner.Up()
	if err != nil {
		t.Fatalf("Up() error = %v", err)
	}
	if len(applied) != 1 || applied[0] != migrations.InitialFile {
		t.Fatalf("applied = %v, want [%s]", applied, migrations.InitialFile)
	}

	if err := pb.DB().NewQuery(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='agenrail_meta'`).Row(&count); err != nil {
		t.Fatalf("query sqlite_master after up: %v", err)
	}
	if count != 1 {
		t.Fatalf("agenrail_meta missing after reapply (count=%d)", count)
	}
}
