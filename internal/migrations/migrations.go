// Package migrations registers Agenrail's PocketBase application migrations.
package migrations

import (
	"fmt"
	"sync"

	"github.com/pocketbase/pocketbase/core"
)

// InitialFile is the immutable migration filename/ordering key.
const InitialFile = "1767225600_create_agenrail_meta.go"

var registerOnce sync.Once

// Register adds Agenrail's app migrations to PocketBase's global app migration
// list exactly once. It is safe to call from multiple app instances in tests.
func Register() {
	registerOnce.Do(func() {
		core.AppMigrations.Register(upInitial, downInitial, InitialFile)
	})
}

func upInitial(app core.App) error {
	_, err := app.DB().NewQuery(`
		CREATE TABLE IF NOT EXISTS agenrail_meta (
			[[key]]        TEXT PRIMARY KEY NOT NULL,
			[[value]]      TEXT NOT NULL,
			[[updated_at]] TEXT NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%fZ'))
		)
	`).Execute()
	if err != nil {
		return fmt.Errorf("create agenrail_meta: %w", err)
	}
	return nil
}

func downInitial(app core.App) error {
	_, err := app.DB().NewQuery(`DROP TABLE IF EXISTS agenrail_meta`).Execute()
	if err != nil {
		return fmt.Errorf("drop agenrail_meta: %w", err)
	}
	return nil
}
