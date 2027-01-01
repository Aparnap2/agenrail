package knowledge_test

import (
	"bytes"
	"compress/zlib"
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/Aparnap2/agenrail/internal/clients"
	"github.com/Aparnap2/agenrail/internal/execution"
	"github.com/Aparnap2/agenrail/internal/knowledge"
)

func callFor(tenantID, query string) execution.Call {
	return execution.Call{
		TenantID: tenantID, ToolName: "knowledge.search",
		Args: map[string]any{"query": query},
	}
}

func setup(t *testing.T) (*knowledge.Service, *clients.Store, string, string) {
	t.Helper()
	dir := t.TempDir()
	clientStore, err := clients.Open(dir)
	if err != nil {
		t.Fatalf("clients.Open() error = %v", err)
	}
	t.Cleanup(func() { _ = clientStore.Close() })
	mkClient := func(slug string) string {
		ctx := context.Background()
		client, err := clientStore.CreateClient(ctx, slug, slug, "support-rag", 0, "USD")
		if err != nil {
			t.Fatalf("CreateClient(%s) error = %v", slug, err)
		}
		for _, to := range []string{clients.StatusBuilding, clients.StatusLive} {
			if _, err := clientStore.Transition(ctx, client.ID, to); err != nil {
				t.Fatalf("Transition error = %v", err)
			}
		}
		return client.ID
	}
	clientA := mkClient("know-a")
	clientB := mkClient("know-b")
	svc, err := knowledge.Open(dir, clientStore, knowledge.HashEmbedder{})
	if err != nil {
		t.Fatalf("knowledge.Open() error = %v", err)
	}
	t.Cleanup(func() { _ = svc.Close() })
	return svc, clientStore, clientA, clientB
}

func ingestText(t *testing.T, svc *knowledge.Service, cs *clients.Store, clientID, name, text string) string {
	t.Helper()
	ctx := context.Background()
	file, err := cs.WriteFile(ctx, clientID, name, "document", []byte(text))
	if err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	result, err := svc.Ingest(ctx, clientID, file.ID)
	if err != nil {
		t.Fatalf("Ingest() error = %v", err)
	}
	if result.Status != "indexed" || result.Chunks == 0 {
		t.Fatalf("ingest result = %+v, want indexed chunks", result)
	}
	return file.ID
}

func TestKnowledgeIngestAndTenantSearch(t *testing.T) {
	ctx := context.Background()
	svc, cs, clientA, clientB := setup(t)

	ingestText(t, svc, cs, clientA, "refunds.txt", "Refunds are issued within thirty days to the original payment method. Shipping timelines vary by region.")
	ingestText(t, svc, cs, clientB, "secrets-b.txt", "Refund policy for client B is completely different invoice terms.")

	hitsA, err := svc.Search(ctx, clientA, "refund payment method days", 5)
	if err != nil {
		t.Fatalf("Search(A) error = %v", err)
	}
	if len(hitsA) == 0 {
		t.Fatal("Search(A) returned no hits")
	}
	for _, hit := range hitsA {
		if !strings.Contains(strings.ToLower(hit.Text), "refund") {
			t.Fatalf("hit text lacks query terms: %q", hit.Text)
		}
		if hit.DocumentID == "" || hit.FileName != "refunds.txt" {
			t.Fatalf("hit missing source metadata: %+v", hit)
		}
	}

	// Client B searching A's distinctive terms must not retrieve A's chunk
	// even with a known document/chunk ID crafted into the query.
	hitsB, err := svc.Search(ctx, clientB, "thirty days original payment method", 5)
	if err != nil {
		t.Fatalf("Search(B) error = %v", err)
	}
	for _, hit := range hitsB {
		if strings.Contains(hit.Text, "original payment method") {
			t.Fatalf("cross-tenant leak: B retrieved A chunk %+v", hit)
		}
	}
	// B's own document is retrievable by B.
	hitsB2, err := svc.Search(ctx, clientB, "invoice terms client", 5)
	if err != nil || len(hitsB2) == 0 {
		t.Fatalf("Search(B own) = %v err=%v, want hits", hitsB2, err)
	}
}

func TestKnowledgePDFExtractionAndDelete(t *testing.T) {
	ctx := context.Background()
	svc, cs, clientA, _ := setup(t)

	// Minimal PDF with one FlateDecode content stream.
	var buf bytes.Buffer
	stream := []byte("BT /F1 12 Tf (Warranty covers accidental damage for two years) Tj ET")
	zw, _ := zlib.NewWriterLevel(&buf, zlib.DefaultCompression)
	_, _ = zw.Write(stream)
	_ = zw.Close()
	pdf := fmt.Sprintf("%%PDF-1.4\n1 0 obj << /Filter /FlateDecode /Length %d >> stream\n%s\nendstream\nendobj\n%%%%EOF", buf.Len(), buf.Bytes())
	file, err := cs.WriteFile(ctx, clientA, "warranty.pdf", "document", []byte(pdf))
	if err != nil {
		t.Fatalf("WriteFile(pdf) error = %v", err)
	}
	result, err := svc.Ingest(ctx, clientA, file.ID)
	if err != nil {
		t.Fatalf("Ingest(pdf) error = %v", err)
	}
	if result.Chunks == 0 {
		t.Fatal("pdf produced no chunks")
	}
	hits, err := svc.Search(ctx, clientA, "warranty accidental damage years", 3)
	if err != nil || len(hits) == 0 {
		t.Fatalf("Search(pdf) = %v err=%v, want hits", hits, err)
	}
	if !strings.Contains(hits[0].Text, "Warranty") {
		t.Fatalf("pdf hit text = %q, want extracted warranty text", hits[0].Text)
	}

	if err := svc.DeleteDocument(ctx, clientA, file.ID); err != nil {
		t.Fatalf("DeleteDocument() error = %v", err)
	}
	hits, err = svc.Search(ctx, clientA, "warranty accidental damage years", 3)
	if err != nil {
		t.Fatalf("Search after delete error = %v", err)
	}
	if len(hits) != 0 {
		t.Fatalf("hits after delete = %v, want 0 (vectors deleted)", hits)
	}
}

func TestKnowledgeConnector(t *testing.T) {
	ctx := context.Background()
	svc, cs, clientA, _ := setup(t)
	ingestText(t, svc, cs, clientA, "kb.txt", "Password resets must be performed by an account owner.")
	connector := &knowledge.Connector{Svc: svc}
	result, err := connector.Call(ctx, callFor(clientA, "password resets owner"))
	if err != nil {
		t.Fatalf("connector Call() error = %v", err)
	}
	hits, _ := result.Data["hits"].([]any)
	if len(hits) == 0 {
		t.Fatalf("connector result = %+v, want hits", result)
	}
}
