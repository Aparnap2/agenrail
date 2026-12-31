package gate2_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
)

func readSSEMessage(reader *bufio.Reader) (event, data string, err error) {
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return "", "", err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			return event, data, nil
		}
		switch {
		case strings.HasPrefix(line, "event:"):
			event = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		case strings.HasPrefix(line, "data:"):
			data = strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		}
	}
}

func TestA10PocketBaseRealtimeSSEUnderConcurrentWriteLoad(t *testing.T) {
	pb := newExperimentApp(t)

	coll := core.NewBaseCollection("a10_notes")
	coll.ListRule = rulePtr("")
	coll.ViewRule = rulePtr("")
	coll.Fields.Add(&core.TextField{Name: "body"})
	if err := pb.Save(coll); err != nil {
		t.Fatalf("save collection: %v", err)
	}
	store := setupVectorStore(t, pb, 2)

	apiRouter, err := apis.NewRouter(pb)
	if err != nil {
		t.Fatalf("apis.NewRouter() error = %v", err)
	}
	handler, err := apiRouter.BuildMux()
	if err != nil {
		t.Fatalf("apiRouter.BuildMux() error = %v", err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/api/realtime", nil)
	if err != nil {
		t.Fatalf("build SSE request: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("SSE request error = %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("SSE status = %d, want 200", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "text/event-stream") {
		t.Fatalf("SSE content-type = %q, want text/event-stream", ct)
	}

	reader := bufio.NewReader(resp.Body)
	event, data, err := readSSEMessage(reader)
	if err != nil {
		t.Fatalf("read first SSE message: %v", err)
	}
	if event != "PB_CONNECT" {
		t.Fatalf("first SSE event = %q, want PB_CONNECT", event)
	}
	var connect struct {
		ClientID string `json:"clientId"`
	}
	if err := json.Unmarshal([]byte(data), &connect); err != nil {
		t.Fatalf("decode PB_CONNECT data: %v (data=%s)", err, data)
	}
	if connect.ClientID == "" {
		t.Fatal("PB_CONNECT clientId is empty")
	}

	subBody, err := json.Marshal(map[string]any{
		"clientId":      connect.ClientID,
		"subscriptions": []string{"a10_notes/*"},
	})
	if err != nil {
		t.Fatalf("marshal subscribe body: %v", err)
	}
	subResp, err := http.Post(server.URL+"/api/realtime", "application/json", bytes.NewReader(subBody))
	if err != nil {
		t.Fatalf("subscribe request error = %v", err)
	}
	defer subResp.Body.Close()
	if subResp.StatusCode != http.StatusNoContent {
		t.Fatalf("subscribe status = %d, want 204", subResp.StatusCode)
	}

	events := make(chan string, 64)
	go func() {
		for {
			ev, data, err := readSSEMessage(reader)
			if err != nil {
				return
			}
			if ev == "" && data == "" {
				return
			}
			if strings.Contains(data, `"action":"create"`) {
				events <- data
			}
		}
	}()

	const n = 20
	errCh := make(chan error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			record := core.NewRecord(coll)
			record.Set("body", fmt.Sprintf("note-%d", i))
			if err := pb.Save(record); err != nil {
				errCh <- err
				return
			}
			if err := store.Upsert(ctx, "tenant-a", fmt.Sprintf("note-%d", i), []float32{float32(i), 0}); err != nil {
				errCh <- err
				return
			}
		}(i)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent write error = %v", err)
	}

	ids := make(map[string]bool)
	for i := 0; i < n; i++ {
		select {
		case data := <-events:
			var envelope struct {
				Action string `json:"action"`
				Record struct {
					ID string `json:"id"`
				} `json:"record"`
			}
			if err := json.Unmarshal([]byte(data), &envelope); err != nil {
				t.Fatalf("decode realtime create data: %v (data=%s)", err, data)
			}
			if envelope.Action != "create" {
				t.Fatalf("realtime action = %q, want create (data=%s)", envelope.Action, data)
			}
			if envelope.Record.ID == "" {
				t.Fatalf("realtime create record id is empty (data=%s)", data)
			}
			ids[envelope.Record.ID] = true
		case <-time.After(30 * time.Second):
			t.Fatalf("only %d of %d create events received", len(ids), n)
		}
	}
	if len(ids) != n {
		t.Fatalf("received %d unique create ids, want %d", len(ids), n)
	}
}
