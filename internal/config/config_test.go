package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MaxsysLab/herald/internal/knowledge"
	"github.com/MaxsysLab/herald/internal/llm"
)

func TestSaveLoadRoundTrip(t *testing.T) {
	cfg := &ProjectConfig{
		Name: "bloom-cafe",
		Profile: knowledge.BusinessProfile{
			Name: "Bloom Café",
			Services: []knowledge.Service{
				{Name: "Cappuccino", Price: &knowledge.Money{Amount: "4.50", Currency: "USD"}},
			},
		},
		LLM:      llm.ProviderConfig{Provider: "groq", Model: "llama-3.3-70b-versatile"},
		MinScore: 0.4,
	}

	path := filepath.Join(t.TempDir(), "project.json")
	if err := cfg.Save(path); err != nil {
		t.Fatalf("save: %v", err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}

	if got.Name != cfg.Name || got.MinScore != cfg.MinScore {
		t.Fatalf("scalar mismatch: %+v", got)
	}
	if got.LLM.Provider != "groq" {
		t.Fatalf("llm provider not preserved: %+v", got.LLM)
	}
	if len(got.Profile.Services) != 1 || got.Profile.Services[0].Price.String() != "USD 4.50" {
		t.Fatalf("profile not preserved: %+v", got.Profile)
	}
}

func TestLoadMissingFile(t *testing.T) {
	if _, err := Load(filepath.Join(t.TempDir(), "nope.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("want a not-exist error, got %v", err)
	}
}

func TestLoadAcceptsAByteOrderMark(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bom.json")
	if err := os.WriteFile(path, []byte("\xef\xbb\xbf{\"name\":\"sunrise\"}"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || got.Name != "sunrise" {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestLoadNamesTheLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "typo.json")
	if err := os.WriteFile(path, []byte("{\n  \"name\": \"a\"\n  \"min_score\": 1\n}"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Load(path)
	if err == nil || !strings.Contains(err.Error(), "line 3") {
		t.Fatalf("want line 3 in the error, got %v", err)
	}
}
