package gate2_test

import (
	"context"
	"database/sql"
	"testing"
)

func TestA06PerConnectionPragmasOnBothDatabases(t *testing.T) {
	pb := newExperimentApp(t)
	pools := []struct {
		name string
		db   *sql.DB
		n    int
	}{
		{"data-concurrent", mustDataConcurrentDB(t, pb), 4},
		{"data-nonconcurrent", mustDataNonconcurrentDB(t, pb), 1},
		{"aux-concurrent", mustAuxConcurrentDB(t, pb), 3},
		{"aux-nonconcurrent", mustAuxNonconcurrentDB(t, pb), 1},
	}
	for _, pool := range pools {
		t.Run(pool.name, func(t *testing.T) {
			ctx := context.Background()
			conns := make([]*sql.Conn, 0, pool.n)
			for i := 0; i < pool.n; i++ {
				conn, err := pool.db.Conn(ctx)
				if err != nil {
					t.Fatalf("acquire conn %d: %v", i, err)
				}
				conns = append(conns, conn)
			}
			defer func() {
				for _, conn := range conns {
					_ = conn.Close()
				}
			}()

			for i, conn := range conns {
				requirePragmas(t, conn)
				var version string
				if err := conn.QueryRowContext(ctx, "SELECT vec_version()").Scan(&version); err != nil {
					t.Fatalf("conn %d vec_version(): %v", i, err)
				}
				if version != "v0.1.7-alpha.2" {
					t.Fatalf("conn %d vec_version() = %q, want v0.1.7-alpha.2", i, version)
				}
			}
		})
	}
}
