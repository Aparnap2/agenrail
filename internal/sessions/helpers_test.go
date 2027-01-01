package sessions_test

import (
	"context"
	"iter"
	"os"
	"path/filepath"
	"testing"

	"github.com/Aparnap2/agenrail/internal/sessions"
	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/functiontool"
	"google.golang.org/genai"
)

// fakeModel is a deterministic in-memory model (from the Phase 0 spike): it
// requests the echo tool once, then answers with final text.
type fakeModel struct{ calls int }

func (m *fakeModel) Name() string                     { return "fake-model" }
func (m *fakeModel) Capabilities() model.Capabilities { return model.Capabilities{} }
func (m *fakeModel) GenerateContent(ctx context.Context, req *model.LLMRequest, stream bool) iter.Seq2[*model.LLMResponse, error] {
	return func(yield func(*model.LLMResponse, error) bool) {
		m.calls++
		last := req.Contents[len(req.Contents)-1]
		hasResponse := false
		for _, p := range last.Parts {
			if p.FunctionResponse != nil {
				hasResponse = true
			}
		}
		var content *genai.Content
		if hasResponse {
			content = &genai.Content{Role: "model", Parts: []*genai.Part{{Text: "final answer"}}}
		} else {
			content = &genai.Content{Role: "model", Parts: []*genai.Part{{
				FunctionCall: &genai.FunctionCall{ID: "call-1", Name: "echo", Args: map[string]any{"text": "hello"}},
			}}}
		}
		yield(&model.LLMResponse{Content: content, TurnComplete: true}, nil)
	}
}

type echoArgs struct {
	Text string `json:"text"`
}

type echoResult struct {
	Echo string `json:"echo"`
}

func newEchoTool(t *testing.T, calls *int) tool.Tool {
	t.Helper()
	echoTool, err := functiontool.New(functiontool.Config{
		Name:        "echo",
		Description: "Echo text back",
	}, func(c agent.Context, args echoArgs) (echoResult, error) {
		*calls++
		return echoResult{Echo: "echo:" + args.Text}, nil
	})
	if err != nil {
		t.Fatalf("functiontool.New() error = %v", err)
	}
	return echoTool
}

func openTestStore(t *testing.T, dir string, opts ...sessions.Option) *sessions.Store {
	t.Helper()
	store, err := sessions.Open(filepath.Join(dir, "adk_sessions.db"), opts...)
	if err != nil {
		t.Fatalf("sessions.Open() error = %v", err)
	}
	t.Cleanup(func() {
		_ = store.Close()
	})
	return store
}

func testRef(userID, sessionID string) sessions.Ref {
	return sessions.Ref{AppName: sessions.AppName, UserID: userID, SessionID: sessionID}
}

func containsRef(refs []sessions.Ref, want sessions.Ref) bool {
	for _, ref := range refs {
		if ref == want {
			return true
		}
	}
	return false
}

func writeCorruptFile(path string) error {
	// Not a SQLite database: Open must fail closed rather than fall back.
	return os.WriteFile(path, []byte("this is not a sqlite database file at all"), 0o644)
}
