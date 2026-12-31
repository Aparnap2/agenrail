// Package vectors defines Agenrail's storage-agnostic vector retrieval boundary.
//
// The Gate 2 sqlite-vec adapter lives in the sqlitevec subpackage. The
// interface is intentionally small: it proves tenant-filtered vector storage
// without committing to RAG ingestion, chunking, or a production retrieval
// pipeline.
package vectors

import "context"

// Match is a single tenant-filtered nearest-neighbour result.
type Match struct {
	ItemID   string
	TenantID string
	Distance float64
}

// VectorStore stores embeddings and answers tenant-filtered nearest-neighbour
// queries. Implementations must never return rows belonging to another tenant.
type VectorStore interface {
	// Upsert stores or replaces the embedding for itemID within tenantID.
	Upsert(ctx context.Context, tenantID, itemID string, values []float32) error
	// Delete removes itemID within tenantID. It is a no-op when absent.
	Delete(ctx context.Context, tenantID, itemID string) error
	// Search returns up to k nearest items for tenantID, ordered by distance.
	Search(ctx context.Context, tenantID string, query []float32, k int) ([]Match, error)
	// Close releases resources owned by the store.
	Close() error
}
