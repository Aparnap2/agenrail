package vectors

import (
	"fmt"

	_ "github.com/asg017/sqlite-vec-go-bindings/ncruces"
	_ "github.com/ncruces/go-sqlite3/driver"
	"github.com/pocketbase/dbx"
)

// PocketDBConnect is the production PocketBase DBConnect selected by
// ADR-0002 (same-DB ncruces + sqlite-vec): every PocketBase pooled
// connection opens via ncruces/go-sqlite3 with sqlite-vec registered and
// the exact PRAGMA set, over a properly encoded file: DSN.
func PocketDBConnect(dbPath string) (*dbx.DB, error) {
	dsn, err := FileDSN(dbPath, SQLitePragmas()...)
	if err != nil {
		return nil, fmt.Errorf("build sqlite DSN: %w", err)
	}
	return dbx.Open("sqlite3", dsn)
}
