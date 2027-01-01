package gate2_test

import (
	"context"
	"database/sql"
	"fmt"
	"sync"
	"testing"
	"time"

	vec "github.com/asg017/sqlite-vec-go-bindings/ncruces"

	"github.com/Aparnap2/agenrail/internal/vectors/gate2"
)

func serializeDim2(t *testing.T, values []float32) []byte {
	t.Helper()
	blob, err := vec.SerializeFloat32(values)
	if err != nil {
		t.Fatalf("serialize vector: %v", err)
	}
	return blob
}

func TestA01PooledConnectionsExposeVectorModule(t *testing.T) {
	pb := newExperimentApp(t)
	pools := []struct {
		name string
		db   *sql.DB
		n    int
	}{
		{"data-concurrent", mustDataConcurrentDB(t, pb), 12},
		{"aux-concurrent", mustAuxConcurrentDB(t, pb), 6},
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
				var version string
				if err := conn.QueryRowContext(ctx, "SELECT vec_version()").Scan(&version); err != nil {
					t.Fatalf("conn %d vec_version(): %v", i, err)
				}
				if version != "v0.1.7-alpha.2" {
					t.Fatalf("conn %d vec_version() = %q, want v0.1.7-alpha.2", i, version)
				}
				probe := fmt.Sprintf("temp.a01_probe_%d", i)
				ddl := fmt.Sprintf("CREATE VIRTUAL TABLE %s USING vec0(embedding float[2])", probe)
				if _, err := conn.ExecContext(ctx, ddl); err != nil {
					t.Fatalf("conn %d probe vec0 create: %v", i, err)
				}
				if _, err := conn.ExecContext(ctx, "DROP TABLE "+probe); err != nil {
					t.Fatalf("conn %d probe vec0 drop: %v", i, err)
				}
			}
		})
	}
}

func TestA02CreateVectorTableOnOneConnectionQueryFromAnother(t *testing.T) {
	pb := newExperimentApp(t)
	db := mustDataConcurrentDB(t, pb)
	ctx := context.Background()

	connA, err := db.Conn(ctx)
	if err != nil {
		t.Fatalf("acquire connA: %v", err)
	}
	defer func() { _ = connA.Close() }()

	connB, err := db.Conn(ctx)
	if err != nil {
		t.Fatalf("acquire connB: %v", err)
	}
	defer func() { _ = connB.Close() }()

	if _, err := connA.ExecContext(ctx, `CREATE VIRTUAL TABLE a02_vectors USING vec0(embedding float[2], tenant_id text, item_id text)`); err != nil {
		t.Fatalf("create a02_vectors: %v", err)
	}

	blob1 := serializeDim2(t, []float32{1, 0})
	if _, err := connA.ExecContext(ctx,
		`INSERT INTO a02_vectors (rowid, embedding, tenant_id, item_id) VALUES (1, ?, 'tenant', 'a')`,
		blob1,
	); err != nil {
		t.Fatalf("insert a on connA: %v", err)
	}

	rows, err := connB.QueryContext(ctx,
		`SELECT item_id FROM a02_vectors WHERE embedding MATCH ? AND k = 10 AND tenant_id = 'tenant' ORDER BY distance`,
		serializeDim2(t, []float32{1, 0}),
	)
	if err != nil {
		t.Fatalf("query a02_vectors from connB: %v", err)
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("scan a02 row: %v", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows error: %v", err)
	}
	rows.Close()
	if len(ids) != 1 || ids[0] != "a" {
		t.Fatalf("ids from connB = %v, want [a]", ids)
	}

	blob2 := serializeDim2(t, []float32{0, 1})
	if _, err := connB.ExecContext(ctx,
		`INSERT INTO a02_vectors (rowid, embedding, tenant_id, item_id) VALUES (2, ?, 'tenant', 'b')`,
		blob2,
	); err != nil {
		t.Fatalf("insert b on connB: %v", err)
	}

	rows, err = connA.QueryContext(ctx,
		`SELECT item_id FROM a02_vectors WHERE embedding MATCH ? AND k = 10 AND tenant_id = 'tenant' ORDER BY distance`,
		serializeDim2(t, []float32{0.9, 0.1}),
	)
	if err != nil {
		t.Fatalf("query a02_vectors from connA: %v", err)
	}
	ids = nil
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("scan a2 row: %v", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows error: %v", err)
	}
	rows.Close()
	if len(ids) != 2 || ids[0] != "a" || ids[1] != "b" {
		t.Fatalf("ids from connA = %v, want [a b]", ids)
	}
}

func TestA03ConcurrentVectorInsertsAcrossPooledConnections(t *testing.T) {
	pb := newExperimentApp(t)
	db := mustDataConcurrentDB(t, pb)
	ctx := context.Background()

	if _, err := db.ExecContext(ctx, `CREATE VIRTUAL TABLE a03_vectors USING vec0(embedding float[2], tenant_id text, item_id text)`); err != nil {
		t.Fatalf("create a03_vectors: %v", err)
	}

	const workers = 6
	const perWorker = 8
	start := make(chan struct{})
	errCh := make(chan error, workers)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			conn, err := db.Conn(ctx)
			if err != nil {
				errCh <- err
				return
			}
			defer func() { _ = conn.Close() }()
			<-start
			for i := 0; i < perWorker; i++ {
				rowid := w*perWorker + i + 1
				if _, err := conn.ExecContext(ctx,
					`INSERT INTO a03_vectors (rowid, embedding, tenant_id, item_id) VALUES (?, ?, ?, ?)`,
					rowid, serializeDim2(t, []float32{1, 0}), fmt.Sprintf("tenant-%d", w), fmt.Sprintf("item-%d", rowid),
				); err != nil {
					errCh <- err
					return
				}
			}
		}(w)
	}
	close(start)
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent insert error = %v", err)
	}

	var count int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM a03_vectors`).Scan(&count); err != nil {
		t.Fatalf("count a03 rows: %v", err)
	}
	if count != workers*perWorker {
		t.Fatalf("a03 row count = %d, want %d", count, workers*perWorker)
	}
	var integrity string
	if err := db.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&integrity); err != nil {
		t.Fatalf("integrity_check: %v", err)
	}
	if integrity != "ok" {
		t.Fatalf("integrity_check = %q, want ok", integrity)
	}

	// Exercise the real adapter upsert path under concurrency as well.
	store := setupVectorStore(t, pb, 2)
	adapterErrs := make(chan error, workers)
	var adapterWG sync.WaitGroup
	for w := 0; w < workers; w++ {
		adapterWG.Add(1)
		go func(w int) {
			defer adapterWG.Done()
			tenant := fmt.Sprintf("tenant-%d", w)
			for i := 0; i < perWorker; i++ {
				itemID := fmt.Sprintf("adapter-item-%d-%d", w, i)
				if err := store.Upsert(ctx, tenant, itemID, []float32{1, 0}); err != nil {
					adapterErrs <- fmt.Errorf("Upsert %s/%s: %w", tenant, itemID, err)
					return
				}
			}
		}(w)
	}
	adapterWG.Wait()
	close(adapterErrs)
	for err := range adapterErrs {
		t.Fatalf("concurrent adapter upsert error = %v", err)
	}
	for w := 0; w < workers; w++ {
		tenant := fmt.Sprintf("tenant-%d", w)
		matches, err := store.Search(ctx, tenant, []float32{1, 0}, perWorker+5)
		if err != nil {
			t.Fatalf("Search(%s) after concurrent upserts: %v", tenant, err)
		}
		if len(matches) != perWorker {
			t.Fatalf("Search(%s) returned %d matches, want %d", tenant, len(matches), perWorker)
		}
		for _, match := range matches {
			if match.TenantID != tenant {
				t.Fatalf("match %+v leaked tenant %q into %q", match, match.TenantID, tenant)
			}
		}
	}
}

func TestA04ConcurrentTenantFilteredKNN(t *testing.T) {
	pb := newExperimentApp(t)
	store := setupVectorStore(t, pb, 2)
	ctx := context.Background()

	if err := store.Upsert(ctx, "tenant-a", "a-1", []float32{1, 0}); err != nil {
		t.Fatalf("Upsert tenant-a/a-1: %v", err)
	}
	if err := store.Upsert(ctx, "tenant-a", "a-2", []float32{0, 1}); err != nil {
		t.Fatalf("Upsert tenant-a/a-2: %v", err)
	}
	if err := store.Upsert(ctx, "tenant-b", "b-1", []float32{1, 0}); err != nil {
		t.Fatalf("Upsert tenant-b/b-1: %v", err)
	}

	const goroutines = 8
	const iterations = 25
	errCh := make(chan error, goroutines*iterations)
	var wg sync.WaitGroup
	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			tenant := "tenant-a"
			if g%2 == 1 {
				tenant = "tenant-b"
			}
			expectedFirst := "a-1"
			if tenant == "tenant-b" {
				expectedFirst = "b-1"
			}
			for i := 0; i < iterations; i++ {
				matches, err := store.Search(ctx, tenant, []float32{1, 0}, 3)
				if err != nil {
					errCh <- err
					continue
				}
				if len(matches) > 2 {
					errCh <- fmt.Errorf("tenant %s: got %d matches, want at most 2", tenant, len(matches))
					continue
				}
				if len(matches) == 0 {
					continue
				}
				for _, match := range matches {
					if match.TenantID != tenant {
						errCh <- fmt.Errorf("match %+v has tenant %q, want %q", match, match.TenantID, tenant)
						continue
					}
				}
				if matches[0].ItemID != expectedFirst {
					errCh <- fmt.Errorf("first match for tenant %s = %q, want %q", tenant, matches[0].ItemID, expectedFirst)
				}
			}
		}(g)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent tenant-filtered KNN error = %v", err)
	}
}

func TestA05PoolChurnRetainsVectorModuleAndPragmas(t *testing.T) {
	cfg := gate2.Config{
		DataDir:          t.TempDir(),
		DataMaxOpenConns: 2,
		DataMaxIdleConns: 1,
		AuxMaxOpenConns:  1,
		AuxMaxIdleConns:  1,
	}
	pb := newExperimentAppWithConfig(t, cfg)
	dataDB := mustDataConcurrentDB(t, pb)
	auxDB := mustAuxConcurrentDB(t, pb)
	ctx := context.Background()

	store := setupVectorStore(t, pb, 2)
	if err := store.Upsert(ctx, "tenant-a", "a-1", []float32{1, 0}); err != nil {
		t.Fatalf("seed Upsert(): %v", err)
	}
	if err := store.Upsert(ctx, "tenant-a", "a-2", []float32{0, 1}); err != nil {
		t.Fatalf("seed Upsert(): %v", err)
	}

	for _, db := range []*sql.DB{dataDB, auxDB} {
		db.SetConnMaxLifetime(5 * time.Millisecond)
		db.SetConnMaxIdleTime(5 * time.Millisecond)
	}

	const iterations = 30
	for i := 0; i < iterations; i++ {
		// Wait past the lifetime/idle limit so the next acquisition cannot
		// reuse the previous connection.
		time.Sleep(6 * time.Millisecond)

		dataConn, err := dataDB.Conn(ctx)
		if err != nil {
			t.Fatalf("iteration %d acquire data conn: %v", i, err)
		}
		var version string
		if err := dataConn.QueryRowContext(ctx, "SELECT vec_version()").Scan(&version); err != nil {
			t.Fatalf("iteration %d data vec_version(): %v", i, err)
		}
		if version != "v0.1.7-alpha.2" {
			t.Fatalf("iteration %d data vec_version() = %q", i, version)
		}
		requirePragmas(t, dataConn)
		probe := fmt.Sprintf("temp.a05_probe_%d", i)
		if _, err := dataConn.ExecContext(ctx, fmt.Sprintf("CREATE VIRTUAL TABLE %s USING vec0(embedding float[2])", probe)); err != nil {
			t.Fatalf("iteration %d probe vec0 create: %v", i, err)
		}
		if _, err := dataConn.ExecContext(ctx, "DROP TABLE "+probe); err != nil {
			t.Fatalf("iteration %d probe vec0 drop: %v", i, err)
		}
		if err := dataConn.Close(); err != nil {
			t.Fatalf("iteration %d close data conn: %v", i, err)
		}

		// KNN through the store must also work after churn.
		matches, err := store.Search(ctx, "tenant-a", []float32{1, 0}, 2)
		if err != nil {
			t.Fatalf("iteration %d Search(): %v", i, err)
		}
		if len(matches) != 2 || matches[0].ItemID != "a-1" {
			t.Fatalf("iteration %d Search() = %+v, want a-1 first", i, matches)
		}

		auxConn, err := auxDB.Conn(ctx)
		if err != nil {
			t.Fatalf("iteration %d acquire aux conn: %v", i, err)
		}
		if err := auxConn.QueryRowContext(ctx, "SELECT vec_version()").Scan(&version); err != nil {
			t.Fatalf("iteration %d aux vec_version(): %v", i, err)
		}
		if version != "v0.1.7-alpha.2" {
			t.Fatalf("iteration %d aux vec_version() = %q", i, version)
		}
		requirePragmas(t, auxConn)
		if err := auxConn.Close(); err != nil {
			t.Fatalf("iteration %d close aux conn: %v", i, err)
		}
	}

	dataStats := dataDB.Stats()
	if dataStats.MaxIdleClosed == 0 && dataStats.MaxLifetimeClosed == 0 {
		t.Fatalf("data pool churn stats = %+v, want at least one recycled connection", dataStats)
	}
	auxStats := auxDB.Stats()
	if auxStats.MaxIdleClosed == 0 && auxStats.MaxLifetimeClosed == 0 {
		t.Fatalf("aux pool churn stats = %+v, want at least one recycled connection", auxStats)
	}
}
