package agent

import (
	"context"
	"fmt"
	"os"

	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/model/gemini"
	"google.golang.org/genai"
)

// GeminiModel builds a real Gemini model from GOOGLE_API_KEY. It is only
// used when the operator explicitly configures a key (dev-agent / serve
// agent runs); tests never call it.
func GeminiModel(ctx context.Context) (model.LLM, error) {
	apiKey := os.Getenv("GOOGLE_API_KEY")
	if apiKey == "" {
		return nil, fmt.Errorf("agent: GOOGLE_API_KEY is not set")
	}
	m, err := gemini.NewModel(ctx, "gemini-flash-latest", &genai.ClientConfig{APIKey: apiKey})
	if err != nil {
		return nil, fmt.Errorf("agent: build gemini model: %w", err)
	}
	return m, nil
}

// DefaultModel returns the Gemini model when GOOGLE_API_KEY is set,
// otherwise a scripted model with no tool calls (final text only).
func DefaultModel(ctx context.Context) (model.LLM, error) {
	if os.Getenv("GOOGLE_API_KEY") != "" {
		return GeminiModel(ctx)
	}
	return &ScriptedModel{}, nil
}
