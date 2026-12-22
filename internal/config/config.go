// Package config persists one business's Herald setup — the structured profile plus
// which LLM provider to use and how conservative to be about grounding. It is stored
// as plain JSON so a business's whole configuration is a single reviewable file.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/MaxsysLab/herald/internal/embed"
	"github.com/MaxsysLab/herald/internal/knowledge"
	"github.com/MaxsysLab/herald/internal/llm"
)

// ProjectConfig is the complete, portable configuration for one deployed officer:
// the business identity, its knowledge, the chosen providers, and grounding strictness.
type ProjectConfig struct {
	Name      string                    `json:"name"`
	Profile   knowledge.BusinessProfile `json:"profile"`
	Knowledge []knowledge.Passage       `json:"knowledge"` // KB source text (vectors recomputed on load)
	LLM       llm.ProviderConfig        `json:"llm"`
	Embed     embed.ProviderConfig      `json:"embed"`
	MinScore  float64                   `json:"min_score"` // grounding threshold; 0 → officer default
}

// Load reads a ProjectConfig from a JSON file. A missing file is reported so that
// errors.Is(err, os.ErrNotExist) holds; every other failure names the file and what
// is wrong with it.
func Load(path string) (*ProjectConfig, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("config: read %s: %w", path, err)
	}
	// Some Windows editors put a byte order mark at the start of a UTF-8 file.
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	var c ProjectConfig
	if err := json.Unmarshal(raw, &c); err != nil {
		var syn *json.SyntaxError
		if errors.As(err, &syn) {
			line := 1 + bytes.Count(raw[:min(int(syn.Offset), len(raw))], []byte("\n"))
			return nil, fmt.Errorf("config: parse %s: line %d: %w", path, line, err)
		}
		return nil, fmt.Errorf("config: parse %s: %w", path, err)
	}
	return &c, nil
}

// Save writes the config to a JSON file (0600 for a new one — it may name a provider,
// though never a secret: API keys come from the environment, not this file). A save
// that fails leaves the file as it was.
func (c *ProjectConfig) Save(path string) error {
	raw, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return fmt.Errorf("config: marshal: %w", err)
	}
	if err := replaceFile(path, raw); err != nil {
		return fmt.Errorf("config: write %s: %w", path, err)
	}
	return nil
}

// replaceFile writes raw to a temporary file beside path, then renames it into place,
// so that path never holds half a file. It needs to be able to write in the folder.
func replaceFile(path string, raw []byte) (err error) {
	// A linked file stays linked: the file it points to is the one replaced.
	if target, linkErr := filepath.EvalSymlinks(path); linkErr == nil {
		path = target
	}
	mode := os.FileMode(0o600)
	if info, statErr := os.Stat(path); statErr == nil {
		mode = info.Mode().Perm()
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()
	if _, err = tmp.Write(raw); err != nil {
		return err
	}
	if err = os.Chmod(tmp.Name(), mode); err != nil {
		return err
	}
	if err = tmp.Sync(); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
