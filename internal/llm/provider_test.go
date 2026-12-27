package llm

import (
	"strings"
	"testing"
)

func TestResolveAppliesProviderDefaultsAndEnvironmentKeys(t *testing.T) {
	t.Setenv("GROQ_API_KEY", "groq-from-env")
	t.Setenv("OPENAI_API_KEY", "openai-from-env")
	t.Setenv("XAI_API_KEY", "xai-from-env")

	tests := []struct {
		name      string
		provider  string
		baseURL   string
		model     string
		apiKey    string
		wantURL   string
		wantModel string
		wantKey   string
	}{
		{name: "groq default", wantURL: "https://api.groq.com/openai/v1", wantModel: "openai/gpt-oss-120b", wantKey: "groq-from-env"},
		{name: "openai", provider: "openai", wantURL: "https://api.openai.com/v1", wantModel: "gpt-4o-mini", wantKey: "openai-from-env"},
		{name: "grok", provider: "grok", wantURL: "https://api.x.ai/v1", wantModel: "grok-2-latest", wantKey: "xai-from-env"},
		{name: "ollama", provider: "ollama", wantURL: "http://localhost:11434/v1", wantModel: "llama3.1"},
		{name: "custom overrides", provider: "custom", baseURL: "http://gateway.test/v1", model: "local-model", apiKey: "explicit-key", wantURL: "http://gateway.test/v1", wantModel: "local-model", wantKey: "explicit-key"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, err := Resolve(ProviderConfig{
				Provider: tt.provider,
				BaseURL:  tt.baseURL,
				Model:    tt.model,
				APIKey:   tt.apiKey,
			})
			if err != nil {
				t.Fatal(err)
			}
			got, ok := client.(*OpenAICompatClient)
			if !ok {
				t.Fatalf("Resolve returned %T, want *OpenAICompatClient", client)
			}
			wantName := tt.provider
			if wantName == "" {
				wantName = DefaultProvider
			}
			if got.Name() != wantName {
				t.Fatalf("provider name = %q, want %q", got.Name(), wantName)
			}
			if got.BaseURL != tt.wantURL || got.Model != tt.wantModel || got.APIKey != tt.wantKey {
				t.Fatalf("resolved client = %#v, want base URL %q, model %q, key %q", got, tt.wantURL, tt.wantModel, tt.wantKey)
			}
		})
	}
}

func TestResolveRejectsUnsupportedAndIncompleteProviders(t *testing.T) {
	for _, tt := range []struct {
		name     string
		config   ProviderConfig
		contains string
	}{
		{name: "claude", config: ProviderConfig{Provider: "claude"}, contains: "not wired yet"},
		{name: "anthropic alias", config: ProviderConfig{Provider: "anthropic"}, contains: "not wired yet"},
		{name: "custom without endpoint", config: ProviderConfig{Provider: "custom"}, contains: "needs a base URL"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Resolve(tt.config)
			if err == nil || !strings.Contains(err.Error(), tt.contains) {
				t.Fatalf("Resolve(%#v) error = %v, want substring %q", tt.config, err, tt.contains)
			}
		})
	}
}
