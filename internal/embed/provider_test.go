package embed

import (
	"context"
	"reflect"
	"testing"
)

func TestResolveAppliesProviderDefaultsAndEnvironmentKeys(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "openai-from-env")
	t.Setenv("VOYAGE_API_KEY", "voyage-from-env")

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
		{name: "fake default"},
		{name: "fake explicit", provider: "fake"},
		{name: "openai", provider: "openai", wantURL: "https://api.openai.com/v1", wantModel: "text-embedding-3-small", wantKey: "openai-from-env"},
		{name: "voyage", provider: "voyage", wantURL: "https://api.voyageai.com/v1", wantModel: "voyage-3-lite", wantKey: "voyage-from-env"},
		{name: "custom overrides", provider: "custom", baseURL: "http://gateway.test/v1", model: "local-embed", apiKey: "explicit-key", wantURL: "http://gateway.test/v1", wantModel: "local-embed", wantKey: "explicit-key"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Resolve(ProviderConfig{
				Provider: tt.provider,
				BaseURL:  tt.baseURL,
				Model:    tt.model,
				APIKey:   tt.apiKey,
			})
			if err != nil {
				t.Fatal(err)
			}
			if tt.provider == "" || tt.provider == "fake" {
				if _, ok := got.(FakeEmbedder); !ok {
					t.Fatalf("Resolve returned %T, want FakeEmbedder", got)
				}
				return
			}
			client, ok := got.(*OpenAICompatEmbedder)
			if !ok {
				t.Fatalf("Resolve returned %T, want *OpenAICompatEmbedder", got)
			}
			if client.Name() != tt.provider || client.BaseURL != tt.wantURL || client.Model != tt.wantModel || client.APIKey != tt.wantKey {
				t.Fatalf("resolved embedder = %#v, want provider %q, URL %q, model %q, key %q", client, tt.provider, tt.wantURL, tt.wantModel, tt.wantKey)
			}
		})
	}
}

func TestResolveCustomWithoutEndpointReturnsError(t *testing.T) {
	if _, err := Resolve(ProviderConfig{Provider: "custom"}); err == nil {
		t.Fatal("Resolve(custom) succeeded without a base URL")
	}
}

func TestFakeEmbedderIsDeterministicAndUsesConfiguredDimension(t *testing.T) {
	embedder := FakeEmbedder{D: 8}
	vectors, err := embedder.Embed(context.Background(), []string{"Blue fox in the garden", "Blue fox in the garden", "Different topic"})
	if err != nil {
		t.Fatal(err)
	}
	if len(vectors) != 3 {
		t.Fatalf("got %d vectors, want 3", len(vectors))
	}
	for i, vector := range vectors {
		if len(vector) != embedder.Dim() {
			t.Fatalf("vector %d has dimension %d, want %d", i, len(vector), embedder.Dim())
		}
	}
	if !reflect.DeepEqual(vectors[0], vectors[1]) {
		t.Fatal("equal input text produced different vectors")
	}
	if reflect.DeepEqual(vectors[0], vectors[2]) {
		t.Fatal("different input text produced equal vectors")
	}
	if empty, err := embedder.Embed(context.Background(), nil); err != nil || len(empty) != 0 {
		t.Fatalf("empty input = %#v, %v, want an empty result and no error", empty, err)
	}
}
