package main

import (
	"context"
	"fmt"
	"iter"
	"log"
	"os"
	"path/filepath"

	"github.com/glebarez/sqlite"
	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/agent/llmagent"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/runner"
	"google.golang.org/adk/v2/session"
	"google.golang.org/adk/v2/session/database"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/functiontool"
	"google.golang.org/genai"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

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

func main() {
	ctx := context.Background()
	dir, _ := os.MkdirTemp("", "adk-p0-*")
	defer os.RemoveAll(dir)
	dbPath := filepath.Join(dir, "sessions.db")

	toolCalls := 0
	echoTool, err := functiontool.New(functiontool.Config{
		Name:        "echo",
		Description: "Echo text back",
	}, func(c agent.Context, args echoArgs) (echoResult, error) {
		toolCalls++
		return echoResult{Echo: "echo:" + args.Text}, nil
	})
	if err != nil {
		log.Fatal(err)
	}

	a, err := llmagent.New(llmagent.Config{
		Name:        "p0_agent",
		Description: "spike agent",
		Model:       &fakeModel{},
		Tools:       []tool.Tool{echoTool},
	})
	if err != nil {
		log.Fatal(err)
	}

	openSvc := func() session.Service {
		db, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{PrepareStmt: true, Logger: logger.Default.LogMode(logger.Silent)})
		if err != nil {
			log.Fatal(err)
		}
		svc, err := database.NewSessionServiceFromDB(db)
		if err != nil {
			log.Fatal(err)
		}
		if err := database.AutoMigrate(svc); err != nil {
			log.Fatal(err)
		}
		return svc
	}

	svc := openSvc()
	if _, err := svc.Create(ctx, &session.CreateRequest{AppName: "agenrail", UserID: "owner", SessionID: "sess-1"}); err != nil {
		log.Fatal(err)
	}
	r, err := runner.New(runner.Config{AppName: "agenrail", Agent: a, SessionService: svc, AutoCreateSession: true})
	if err != nil {
		log.Fatal(err)
	}

	events := 0
	functionCalls, functionResponses := 0, 0
	for ev, err := range r.Run(ctx, "owner", "sess-1", genai.NewContentFromText("say hello", genai.RoleUser), agent.RunConfig{}) {
		if err != nil {
			log.Fatalf("run error: %v", err)
		}
		events++
		if ev.Content != nil {
			for _, p := range ev.Content.Parts {
				if p.FunctionCall != nil {
					functionCalls++
				}
				if p.FunctionResponse != nil {
					functionResponses++
				}
			}
		}
		fmt.Printf("event author=%s id=%q parts=%d\n", ev.Author, ev.ID, len(ev.Content.Parts))
	}
	fmt.Printf("events=%d functionCalls=%d functionResponses=%d toolCalls=%d\n", events, functionCalls, functionResponses, toolCalls)

	// Simulate process restart: reopen DB and verify persisted session/events.
	svc2 := openSvc()
	got, err := svc2.Get(ctx, &session.GetRequest{AppName: "agenrail", UserID: "owner", SessionID: "sess-1"})
	if err != nil {
		log.Fatalf("get after reopen: %v", err)
	}
	persisted := got.Session.Events().Len()
	fmt.Printf("persisted_reopen_events=%d session_id=%s\n", persisted, got.Session.ID())
}
