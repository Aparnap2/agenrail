// Package knowledge implements tenant-isolated document ingestion and
// retrieval (Slice 8): extraction, deterministic chunking, pluggable
// embeddings, and vector search with the tenant predicate inside the
// vector query plus a metadata join that re-checks ownership.
package knowledge

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Aparnap2/agenrail/internal/clients"
	"github.com/Aparnap2/agenrail/internal/execution"
	"github.com/Aparnap2/agenrail/internal/vectors/sqlitevec"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// DBFileName is the knowledge metadata database file.
const DBFileName = "knowledge.db"

// VectorFileName is the vectors database file.
const VectorFileName = "vectors.db"

// ChunkSizeRunes / ChunkOverlapRunes bound chunking.
const (
	ChunkSizeRunes    = 800
	ChunkOverlapRunes = 100
)

// EmbeddingProvider produces fixed-dimension embeddings.
type EmbeddingProvider interface {
	Dimension() int
	Embed(ctx context.Context, texts []string) ([][]float32, error)
}

// HashEmbedder is the deterministic offline embedder (hashed token
// buckets). Production embedding providers implement the same interface.
type HashEmbedder struct{ Dim int }

// Dimension implements EmbeddingProvider.
func (h HashEmbedder) Dimension() int {
	if h.Dim <= 0 {
		return 256
	}
	return h.Dim
}

var tokenPattern = regexp.MustCompile(`[a-z0-9]+`)

// Embed implements EmbeddingProvider (deterministic, offline).
func (h HashEmbedder) Embed(_ context.Context, texts []string) ([][]float32, error) {
	dim := h.Dimension()
	out := make([][]float32, len(texts))
	for i, text := range texts {
		vec := make([]float32, dim)
		for _, tok := range tokenPattern.FindAllString(strings.ToLower(text), -1) {
			sum := sha256.Sum256([]byte(tok))
			idx := int(binary.LittleEndian.Uint32(sum[:4]) % uint32(dim))
			sign := float32(1)
			if sum[4]%2 == 0 {
				sign = -1
			}
			vec[idx] += sign
		}
		var norm float64
		for _, v := range vec {
			norm += float64(v) * float64(v)
		}
		norm = math.Sqrt(norm)
		if norm > 0 {
			for j := range vec {
				vec[j] = float32(float64(vec[j]) / norm)
			}
		}
		out[i] = vec
	}
	return out, nil
}

// Hit is one retrieval result with source metadata.
type Hit struct {
	ChunkID    string
	DocumentID string
	FileName   string
	ChunkIndex int
	Text       string
	Distance   float64
}

type chunkRow struct {
	ID         string `gorm:"primaryKey"`
	ClientID   string `gorm:"not null;index"`
	DocumentID string `gorm:"not null;index"`
	ChunkIndex int
	Text       string
	CreatedAt  time.Time
}

func (chunkRow) TableName() string { return "knowledge_chunks" }

type docRow struct {
	FileID     string `gorm:"primaryKey"`
	ClientID   string `gorm:"not null;index"`
	Status     string
	ChunkCount int
	ErrorText  string
	UpdatedAt  time.Time
}

func (docRow) TableName() string { return "knowledge_documents" }

// Service is the knowledge store.
type Service struct {
	db       *gorm.DB
	vectors  *sqlitevec.Store
	clients  *clients.Store
	embedder EmbeddingProvider
}

// Open creates the knowledge service under dataDir.
func Open(dataDir string, clientStore *clients.Store, embedder EmbeddingProvider) (*Service, error) {
	if embedder == nil {
		embedder = HashEmbedder{}
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, fmt.Errorf("knowledge: create data directory: %w", err)
	}
	vectors, err := sqlitevec.Open(filepath.Join(dataDir, VectorFileName), embedder.Dimension())
	if err != nil {
		return nil, fmt.Errorf("knowledge: open vector store: %w", err)
	}
	db, err := gorm.Open(sqlite.Open(filepath.Join(dataDir, DBFileName)), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		_ = vectors.Close()
		return nil, fmt.Errorf("knowledge: open database: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		_ = vectors.Close()
		return nil, fmt.Errorf("knowledge: database handle: %w", err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := sqlDB.Ping(); err != nil {
		_ = sqlDB.Close()
		_ = vectors.Close()
		return nil, fmt.Errorf("knowledge: ping database: %w", err)
	}
	if err := db.Exec("PRAGMA journal_mode(WAL)").Error; err != nil {
		_ = sqlDB.Close()
		_ = vectors.Close()
		return nil, fmt.Errorf("knowledge: enable WAL: %w", err)
	}
	if err := db.AutoMigrate(&chunkRow{}, &docRow{}); err != nil {
		_ = sqlDB.Close()
		_ = vectors.Close()
		return nil, fmt.Errorf("knowledge: migrate: %w", err)
	}
	return &Service{db: db, vectors: vectors, clients: clientStore, embedder: embedder}, nil
}

// Close releases stores.
func (s *Service) Close() error {
	if s == nil {
		return nil
	}
	var firstErr error
	if s.db != nil {
		if sqlDB, err := s.db.DB(); err == nil {
			firstErr = sqlDB.Close()
		}
	}
	if s.vectors != nil {
		if err := s.vectors.Close(); err == nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// ExtractText extracts text from PDF or plain-text content.
func ExtractText(content []byte, mime string) (string, error) {
	switch mime {
	case "application/pdf":
		return extractPDFText(content)
	case "text/plain", "application/json":
		if !utf8.Valid(content) {
			return "", errors.New("knowledge: content is not valid UTF-8 text")
		}
		return string(content), nil
	default:
		// Fall back to header sniffing for PDFs regardless of claimed MIME.
		if len(content) >= 4 && string(content[:4]) == "%PDF" {
			return extractPDFText(content)
		}
		return "", fmt.Errorf("knowledge: unsupported document type %s", mime)
	}
}

var pdfStringPattern = regexp.MustCompile(`\((?:\\.|[^()\\]){1,900}\)\s*(?:Tj|TJ|'|")`)

func extractPDFText(content []byte) (string, error) {
	var texts []string
	// Walk streams; try FlateDecode, fall back to raw bytes.
	rest := content
	for {
		start := bytes.Index(rest, []byte("stream"))
		if start < 0 {
			break
		}
		rest = rest[start+len("stream"):]
		rest = bytes.TrimPrefix(rest, []byte("\r\n"))
		rest = bytes.TrimPrefix(rest, []byte("\n"))
		end := bytes.Index(rest, []byte("endstream"))
		if end < 0 {
			break
		}
		stream := rest[:end]
		decoded := stream
		if zr, err := zlib.NewReader(bytes.NewReader(stream)); err == nil {
			if raw, readErr := io.ReadAll(zr); readErr == nil {
				decoded = raw
			}
			_ = zr.Close()
		}
		for _, match := range pdfStringPattern.FindAll(decoded, -1) {
			text := pdfLiteralString(string(match))
			if text != "" {
				texts = append(texts, text)
			}
		}
		rest = rest[end:]
	}
	if len(texts) == 0 {
		// Last resort: literal strings anywhere in the file.
		for _, match := range pdfStringPattern.FindAll(content, -1) {
			if text := pdfLiteralString(string(match)); text != "" {
				texts = append(texts, text)
			}
		}
	}
	if len(texts) == 0 {
		return "", errors.New("knowledge: no extractable text found in PDF")
	}
	return strings.Join(texts, "\n"), nil
}

func pdfLiteralString(match string) string {
	open := strings.Index(match, "(")
	closeIdx := strings.LastIndex(match, ")")
	if open < 0 || closeIdx <= open {
		return ""
	}
	inner := match[open+1 : closeIdx]
	inner = strings.ReplaceAll(inner, "\\(", "(")
	inner = strings.ReplaceAll(inner, "\\)", ")")
	inner = strings.ReplaceAll(inner, "\\\\", "\\")
	return inner
}

// ChunkText splits text into overlapping rune windows.
func ChunkText(text string) []string {
	runes := []rune(text)
	if len(runes) == 0 {
		return nil
	}
	step := ChunkSizeRunes - ChunkOverlapRunes
	if step <= 0 {
		step = ChunkSizeRunes
	}
	var chunks []string
	for start := 0; start < len(runes); start += step {
		end := start + ChunkSizeRunes
		if end > len(runes) {
			end = len(runes)
		}
		chunk := strings.TrimSpace(string(runes[start:end]))
		if chunk != "" {
			chunks = append(chunks, chunk)
		}
		if end == len(runes) {
			break
		}
	}
	return chunks
}

// IngestResult summarizes an ingestion.
type IngestResult struct {
	DocumentID string
	Chunks     int
	Status     string
}

// Ingest extracts, chunks, embeds, and indexes a client file owned by
// clientID. Re-ingesting replaces prior chunks for the document.
func (s *Service) Ingest(ctx context.Context, clientID, fileID string) (IngestResult, error) {
	content, view, err := s.clients.ReadFile(ctx, clientID, fileID)
	if err != nil {
		return IngestResult{}, err
	}
	text, err := ExtractText(content, view.MIME)
	if err != nil {
		_ = s.setDocStatus(ctx, clientID, fileID, "failed", 0, err.Error())
		return IngestResult{}, err
	}
	chunks := ChunkText(text)
	if len(chunks) == 0 {
		_ = s.setDocStatus(ctx, clientID, fileID, "failed", 0, "empty document")
		return IngestResult{}, errors.New("knowledge: document produced no chunks")
	}
	embeddings, err := s.embedder.Embed(ctx, chunks)
	if err != nil {
		_ = s.setDocStatus(ctx, clientID, fileID, "failed", 0, "embedding failed")
		return IngestResult{}, fmt.Errorf("knowledge: embed chunks: %w", err)
	}
	if len(embeddings) != len(chunks) {
		return IngestResult{}, errors.New("knowledge: embedder returned wrong count")
	}

	// Replace prior index for this document.
	_ = s.deleteChunks(ctx, clientID, fileID)

	now := time.Now()
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for i, chunk := range chunks {
			chunkID := fmt.Sprintf("%s-%d", fileID, i)
			if err := tx.Create(&chunkRow{
				ID: chunkID, ClientID: clientID, DocumentID: fileID,
				ChunkIndex: i, Text: chunk, CreatedAt: now,
			}).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return IngestResult{}, fmt.Errorf("knowledge: store chunks: %w", err)
	}
	for i := range chunks {
		chunkID := fmt.Sprintf("%s-%d", fileID, i)
		if err := s.vectors.Upsert(ctx, clientID, chunkID, embeddings[i]); err != nil {
			return IngestResult{}, fmt.Errorf("knowledge: index chunk %d: %w", i, err)
		}
	}
	if err := s.setDocStatus(ctx, clientID, fileID, "indexed", len(chunks), ""); err != nil {
		return IngestResult{}, err
	}
	return IngestResult{DocumentID: fileID, Chunks: len(chunks), Status: "indexed"}, nil
}

func (s *Service) setDocStatus(ctx context.Context, clientID, fileID, status string, chunks int, errorText string) error {
	row := docRow{FileID: fileID, ClientID: clientID, Status: status, ChunkCount: chunks, ErrorText: errorText, UpdatedAt: time.Now()}
	return s.db.WithContext(ctx).Save(&row).Error
}

func (s *Service) deleteChunks(ctx context.Context, clientID, fileID string) error {
	var rows []chunkRow
	if err := s.db.WithContext(ctx).Where("client_id = ? AND document_id = ?", clientID, fileID).Find(&rows).Error; err != nil {
		return err
	}
	for _, row := range rows {
		_ = s.vectors.Delete(ctx, clientID, row.ID)
	}
	return s.db.WithContext(ctx).Where("client_id = ? AND document_id = ?", clientID, fileID).Delete(&chunkRow{}).Error
}

// DeleteDocument removes a document's chunks/vectors for its owner.
func (s *Service) DeleteDocument(ctx context.Context, clientID, fileID string) error {
	if err := s.deleteChunks(ctx, clientID, fileID); err != nil {
		return err
	}
	return s.db.WithContext(ctx).Where("client_id = ? AND file_id = ?", clientID, fileID).Delete(&docRow{}).Error
}

// PurgeClient removes all knowledge data for a client.
func (s *Service) PurgeClient(ctx context.Context, clientID string) error {
	var rows []chunkRow
	if err := s.db.WithContext(ctx).Where("client_id = ?", clientID).Find(&rows).Error; err != nil {
		return err
	}
	for _, row := range rows {
		_ = s.vectors.Delete(ctx, clientID, row.ID)
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("client_id = ?", clientID).Delete(&chunkRow{}).Error; err != nil {
			return err
		}
		return tx.Where("client_id = ?", clientID).Delete(&docRow{}).Error
	})
}

// Search returns tenant-filtered hits with source metadata. The tenant
// predicate is inside the vector SQL query; metadata ownership is
// re-checked on join.
func (s *Service) Search(ctx context.Context, clientID, query string, k int) ([]Hit, error) {
	if clientID == "" {
		return nil, errors.New("knowledge: client id is required")
	}
	if k <= 0 {
		k = 5
	}
	if k > 50 {
		k = 50
	}
	embeddings, err := s.embedder.Embed(ctx, []string{query})
	if err != nil {
		return nil, fmt.Errorf("knowledge: embed query: %w", err)
	}
	matches, err := s.vectors.Search(ctx, clientID, embeddings[0], k*4)
	if err != nil {
		return nil, fmt.Errorf("knowledge: vector search: %w", err)
	}
	hits := make([]Hit, 0, len(matches))
	fileNames := map[string]string{}
	for _, match := range matches {
		var row chunkRow
		if err := s.db.WithContext(ctx).Where("id = ? AND client_id = ?", match.ItemID, clientID).First(&row).Error; err != nil {
			continue // metadata missing or cross-tenant: never surface
		}
		fileName, ok := fileNames[row.DocumentID]
		if !ok {
			if view, ferr := s.clients.GetFile(ctx, clientID, row.DocumentID); ferr == nil {
				fileName = view.Name
			}
			fileNames[row.DocumentID] = fileName
		}
		hits = append(hits, Hit{
			ChunkID: row.ID, DocumentID: row.DocumentID, FileName: fileName,
			ChunkIndex: row.ChunkIndex, Text: row.Text, Distance: match.Distance,
		})
		if len(hits) >= k {
			break
		}
	}
	return hits, nil
}

// Connector adapts Search to the execution connector boundary
// (knowledge.search safe tool).
type Connector struct{ Svc *Service }

// ID implements execution.Connector.
func (c *Connector) ID() string { return "knowledge-connector" }

// Call implements execution.Connector.
func (c *Connector) Call(ctx context.Context, call execution.Call) (execution.Result, error) {
	query, _ := call.Args["query"].(string)
	if query == "" {
		return execution.Result{}, &execution.ProviderError{Deterministic: true, Message: "knowledge.search requires query"}
	}
	k := 5
	if rawK, ok := call.Args["k"].(float64); ok && rawK > 0 {
		k = int(rawK)
	}
	hits, err := c.Svc.Search(ctx, call.TenantID, query, k)
	if err != nil {
		return execution.Result{}, &execution.ProviderError{Deterministic: true, Message: "knowledge search failed"}
	}
	hitData := make([]any, 0, len(hits))
	for _, hit := range hits {
		hitData = append(hitData, map[string]any{
			"chunk_id": hit.ChunkID, "document_id": hit.DocumentID,
			"file_name": hit.FileName, "chunk_index": hit.ChunkIndex,
			"text": hit.Text, "distance": hit.Distance,
		})
	}
	return execution.Result{
		Summary: fmt.Sprintf("%d knowledge hits", len(hits)),
		Data:    map[string]any{"hits": hitData},
	}, nil
}

// Status implements execution.Connector (read-only: unknowns stay unknown).
func (c *Connector) Status(_ context.Context, _ string) (execution.ProviderStatus, error) {
	return execution.ProviderUnknown, nil
}

var _ execution.Connector = (*Connector)(nil)
