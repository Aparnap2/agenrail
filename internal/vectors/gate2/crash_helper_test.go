package gate2_test

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/Aparnap2/agenrail/internal/vectors/gate2"
	"github.com/Aparnap2/agenrail/internal/vectors/sqlitevec"
)

func crashHelperFatal(t *testing.T, format string, args ...any) {
	t.Helper()
	fmt.Fprintf(os.Stderr, "crash helper: "+format+"\n", args...)
	os.Exit(3)
}

func crashVector(id int) []float32 {
	values := make([]float32, 8)
	for bit := 0; bit < 8; bit++ {
		if id&(1<<uint(bit)) != 0 {
			values[bit] = 1
		}
	}
	return values
}

func TestCrashHelperProcess(t *testing.T) {
	if os.Getenv("AGENRAIL_GATE2_CRASH") != "1" {
		t.Skip("crash helper process only")
	}
	dataDir := os.Getenv("AGENRAIL_GATE2_CRASH_DATA_DIR")
	readyPath := os.Getenv("AGENRAIL_GATE2_CRASH_READY")
	ackPath := os.Getenv("AGENRAIL_GATE2_CRASH_ACK")
	if dataDir == "" || readyPath == "" || ackPath == "" {
		t.Skip("crash helper environment is incomplete")
	}

	pb, err := gate2.NewApp(gate2.DefaultConfig(dataDir))
	if err != nil {
		crashHelperFatal(t, "new experimental app: %v", err)
	}
	ctx := context.Background()

	db, err := gate2.DataConcurrentDB(pb)
	if err != nil {
		crashHelperFatal(t, "data concurrent db: %v", err)
	}
	store, err := sqlitevec.NewWithDB(db, 8)
	if err != nil {
		crashHelperFatal(t, "vector store: %v", err)
	}

	if err := os.WriteFile(readyPath, []byte("ready"), 0o644); err != nil {
		crashHelperFatal(t, "write ready file: %v", err)
	}

	ack, err := os.OpenFile(ackPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		crashHelperFatal(t, "open ack file: %v", err)
	}
	defer func() { _ = ack.Close() }()

	for i := 1; ; i++ {
		itemID := fmt.Sprintf("item-%d", i)
		if err := store.Upsert(ctx, "crash", itemID, crashVector(i)); err != nil {
			crashHelperFatal(t, "upsert item-%d: %v", i, err)
		}
		if _, err := pb.DB().NewQuery(`INSERT INTO agenrail_meta ([[key]], [[value]]) VALUES ({:key}, {:value})`).
			Bind(map[string]any{"key": fmt.Sprintf("crash-%d", i), "value": "acked"}).Execute(); err != nil {
			crashHelperFatal(t, "insert meta crash-%d: %v", i, err)
		}
		if _, err := ack.WriteString(fmt.Sprintf("%d\n", i)); err != nil {
			crashHelperFatal(t, "write ack line %d: %v", i, err)
		}
		if err := ack.Sync(); err != nil {
			crashHelperFatal(t, "sync ack line %d: %v", i, err)
		}
		if i%25 == 0 {
			time.Sleep(2 * time.Millisecond)
		}
	}
}
