package llm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGroqDefaultModel(t *testing.T) {
	c, err := Resolve(ProviderConfig{})
	if err != nil {
		t.Fatal(err)
	}
	if got := c.(*OpenAICompatClient).Model; got != "openai/gpt-oss-120b" {
		t.Fatalf("default model = %q", got)
	}
}

func TestCompleteReportsACutOffReply(t *testing.T) {
	for finish, wantErr := range map[string]bool{"stop": false, "length": true} {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"` + finish + `","message":{"content":"We open at"}}]}`))
		}))
		got, err := NewOpenAICompatClient("test", ts.URL, "", "m").Complete(context.Background(), Request{MaxTokens: 10})
		ts.Close()
		if wantErr && (err == nil || !strings.Contains(err.Error(), "token limit")) {
			t.Fatalf("%s: want a token limit error, got %q, %v", finish, got.Text, err)
		}
		if !wantErr && (err != nil || got.Text != "We open at") {
			t.Fatalf("%s: got %q, %v", finish, got.Text, err)
		}
	}
}
