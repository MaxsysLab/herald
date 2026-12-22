package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/MaxsysLab/herald/internal/embed"
	"github.com/MaxsysLab/herald/internal/llm"
)

func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	s, err := New("") // in-memory default config; no keys → verbatim mode
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return httptest.NewServer(s.Handler())
}

func postChat(t *testing.T, base, msg string) chatReplyDTO {
	t.Helper()
	body, _ := json.Marshal(chatRequest{Message: msg})
	resp, err := http.Post(base+"/api/chat", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("chat post: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("chat status = %d", resp.StatusCode)
	}
	var dto chatReplyDTO
	if err := json.NewDecoder(resp.Body).Decode(&dto); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return dto
}

func TestChatAPIStructuredPrice(t *testing.T) {
	ts := newTestServer(t)
	defer ts.Close()
	r := postChat(t, ts.URL, "how much is a cappuccino?")
	if r.Verdict != "answer" || !strings.Contains(r.Text, "4.50") {
		t.Fatalf("price reply wrong: %+v", r)
	}
	if len(r.Citations) == 0 || !strings.HasPrefix(r.Citations[0].Source, "profile:pricing") {
		t.Fatalf("expected profile citation: %+v", r.Citations)
	}
}

func TestChatAPIEscalates(t *testing.T) {
	ts := newTestServer(t)
	defer ts.Close()
	r := postChat(t, ts.URL, "explain quantum chromodynamics please")
	if r.Verdict != "escalate" || r.Escalation == nil {
		t.Fatalf("expected escalation: %+v", r)
	}
}

func TestGreetingNamesTheOfficer(t *testing.T) {
	ts := newTestServer(t)
	defer ts.Close()
	resp, err := http.Get(ts.URL + "/api/greeting")
	if err != nil {
		t.Fatalf("greeting: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	var g map[string]string
	_ = json.NewDecoder(resp.Body).Decode(&g)
	if !strings.Contains(g["greeting"], "Herald") {
		t.Fatalf("greeting should name Herald: %q", g["greeting"])
	}
}

func TestAddKnowledgeThenAnswer(t *testing.T) {
	s, err := New("")
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()

	// A distinctive passage the default KB doesn't contain.
	kb, _ := json.Marshal(map[string]string{
		"source": "kb:loyalty",
		"text":   "loyalty members earn a free pastry after ten stamped visits to the cafe",
	})
	resp, err := http.Post(ts.URL+"/admin/knowledge", "application/json", bytes.NewReader(kb))
	if err != nil || resp.StatusCode != http.StatusNoContent {
		t.Fatalf("add knowledge: err=%v status=%v", err, resp.StatusCode)
	}
	_ = resp.Body.Close()

	r := postChat(t, ts.URL, "do loyalty members earn a free pastry")
	if r.Verdict != "answer" {
		t.Fatalf("expected grounded answer after indexing, got %+v", r)
	}
	if len(r.Citations) == 0 || r.Citations[0].Source != "kb:loyalty" {
		t.Fatalf("expected kb:loyalty citation: %+v", r.Citations)
	}
}

func TestWidgetAndAdminServe(t *testing.T) {
	ts := newTestServer(t)
	defer ts.Close()

	wj, err := http.Get(ts.URL + "/widget.js")
	if err != nil {
		t.Fatalf("widget.js: %v", err)
	}
	body, _ := io.ReadAll(wj.Body)
	_ = wj.Body.Close()
	if wj.StatusCode != 200 || !strings.Contains(string(body), "BASE=") {
		t.Fatalf("widget.js not served correctly (status %d)", wj.StatusCode)
	}

	ad, err := http.Get(ts.URL + "/admin")
	if err != nil {
		t.Fatalf("admin: %v", err)
	}
	_ = ad.Body.Close()
	if ad.StatusCode != 200 {
		t.Fatalf("admin status = %d", ad.StatusCode)
	}
}

func TestNewCreatesTheSampleOnlyWhenTheFileIsMissing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shop.json")
	if _, err := New(path); err != nil {
		t.Fatalf("missing file: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("sample was not written: %v", err)
	}
}

func TestNewNeverOverwritesAConfigItCannotRead(t *testing.T) {
	for name, content := range map[string]string{
		"missing comma": "{\n  \"name\": \"sunrise\"\n  \"min_score\": 0.3\n}\n",
		"empty file":    "",
		"wrong type":    `{"min_score": "high"}`,
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "shop.json")
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := New(path)
			if err == nil || !strings.Contains(err.Error(), path) {
				t.Fatalf("want an error naming %s, got %v", path, err)
			}
			got, err := os.ReadFile(path)
			if err != nil || string(got) != content {
				t.Fatalf("file changed: %q (%v)", got, err)
			}
		})
	}
}

func TestNewStopsWhenTheSampleCannotBeWritten(t *testing.T) {
	path := filepath.Join(t.TempDir(), "no-such-folder", "shop.json")
	if _, err := New(path); err == nil {
		t.Fatal("want an error when the sample cannot be written")
	}
}

func TestChatHandsOffWhenTheModelIsUnreachable(t *testing.T) {
	cfg := DefaultConfig()
	cfg.LLM = llm.ProviderConfig{Provider: "custom", BaseURL: "http://127.0.0.1:1/v1", Model: "x"}
	path := filepath.Join(t.TempDir(), "shop.json")
	if err := cfg.Save(path); err != nil {
		t.Fatal(err)
	}
	s, err := New(path)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	r := postChat(t, ts.URL, "do you have wifi")
	if r.Verdict != "escalate" || r.Escalation == nil || r.Escalation.Reason != "drafting_failed" {
		t.Fatalf("want a handoff, got %+v", r)
	}
}

func TestWriteRoutesAcceptOnlyTheConsolesOwnPage(t *testing.T) {
	t.Setenv("HERALD_CONSOLE_HOSTS", "console.example")
	s, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	bodies := map[string]string{
		"/admin/config":    `{"profile":{"Name":"Changed"}}`,
		"/admin/knowledge": `{"source":"kb:x","text":"changed"}`,
	}
	for name, tc := range map[string]struct {
		host, origin, kind string
		want               int
	}{
		"console page":        {"localhost:8080", "http://localhost:8080", "application/json", 204},
		"with a charset":      {"127.0.0.1:8080", "", "application/json; charset=utf-8", 204},
		"ipv6 loopback":       {"[::1]:8080", "http://[::1]:8080", "application/json", 204},
		"listed name":         {"console.example", "https://console.example", "application/json", 204},
		"form post":           {"localhost:8080", "", "text/plain", 415},
		"no content type":     {"localhost:8080", "", "", 415},
		"another site":        {"localhost:8080", "https://elsewhere.example", "application/json", 403},
		"another local port":  {"localhost:8080", "http://localhost:3000", "application/json", 403},
		"sandboxed page":      {"localhost:8080", "null", "application/json", 403},
		"rebound domain name": {"rebound.example:8080", "http://rebound.example:8080", "application/json", 403},
	} {
		for route, body := range bodies {
			t.Run(name+route, func(t *testing.T) {
				req := httptest.NewRequest(http.MethodPost, route, strings.NewReader(body))
				req.Host = tc.host
				if tc.origin != "" {
					req.Header.Set("Origin", tc.origin)
				}
				if tc.kind != "" {
					req.Header.Set("Content-Type", tc.kind)
				}
				w := httptest.NewRecorder()
				h.ServeHTTP(w, req)
				if w.Code != tc.want {
					t.Fatalf("status %d, want %d: %s", w.Code, tc.want, w.Body)
				}
			})
		}
	}
}

func TestConsolePageIsServedOnlyUnderItsOwnHostNames(t *testing.T) {
	t.Setenv("HERALD_CONSOLE_HOSTS", "console.example")
	s, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	for host, want := range map[string]int{
		"localhost:8080":       http.StatusOK,
		"127.0.0.1:8080":       http.StatusOK,
		"console.example":      http.StatusOK,
		"rebound.example:8080": http.StatusForbidden,
	} {
		req := httptest.NewRequest(http.MethodGet, "/admin", nil)
		req.Host = host
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != want {
			t.Errorf("%s: status %d, want %d", host, w.Code, want)
		}
		if shown := strings.Contains(w.Body.String(), "Cappuccino"); shown != (want == http.StatusOK) {
			t.Errorf("%s: configuration shown = %v", host, shown)
		}
	}
}

func TestConsoleSaysWhenTheFileCannotBeWritten(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shop.json")
	s, err := New(path)
	if err != nil {
		t.Fatal(err)
	}
	// A folder where the file was makes every write fail, whoever runs the test.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	for route, body := range map[string]string{
		"/admin/config":    `{"profile":{"Name":"Changed"}}`,
		"/admin/knowledge": `{"source":"kb:x","text":"changed"}`,
	} {
		req := httptest.NewRequest(http.MethodPost, route, strings.NewReader(body))
		req.Host = "localhost:8080"
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), "not saved") {
			t.Errorf("%s: status %d: %s", route, w.Code, w.Body)
		}
	}
	want := DefaultConfig()
	if s.cfg.Profile.Name != want.Profile.Name || len(s.cfg.Knowledge) != len(want.Knowledge) {
		t.Errorf("an unsaved change stayed: %q, %d passages", s.cfg.Profile.Name, len(s.cfg.Knowledge))
	}
}

// stubEmbedder answers like an embeddings service for the first `good` calls and
// fails after that.
type stubEmbedder struct{ good atomic.Int32 }

func (e *stubEmbedder) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Input []string `json:"input"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if e.good.Add(-1) < 0 {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{}`))
		return
	}
	data := make([]map[string]any, len(req.Input))
	for i := range data {
		data[i] = map[string]any{"index": i, "embedding": []float32{1}}
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
}

func TestAFailedChangeLeavesTheConfigAndTheOfficerAsTheyWere(t *testing.T) {
	for name, tc := range map[string]struct {
		route, body string
		indexes     int32 // how many times the change can be indexed
		unwritable  bool
	}{
		"knowledge, indexing fails": {"/admin/knowledge", `{"source":"kb:x","text":"changed"}`, 0, false},
		"config, indexing fails":    {"/admin/config", "", 0, false},
		"knowledge, save fails":     {"/admin/knowledge", `{"source":"kb:x","text":"changed"}`, 1, true},
		"config, save fails":        {"/admin/config", "", 1, true},
	} {
		t.Run(name, func(t *testing.T) {
			stub := &stubEmbedder{}
			stub.good.Store(1) // the index built at start
			embeddings := httptest.NewServer(stub)
			defer embeddings.Close()
			cfg := DefaultConfig()
			cfg.Embed = embed.ProviderConfig{Provider: "custom", BaseURL: embeddings.URL, Model: "x"}
			path := filepath.Join(t.TempDir(), "shop.json")
			if err := cfg.Save(path); err != nil {
				t.Fatal(err)
			}
			s, err := New(path)
			if err != nil {
				t.Fatal(err)
			}
			officerBefore, passages := s.off, len(s.cfg.Knowledge)
			body := tc.body
			if body == "" {
				changed := *cfg
				changed.Profile.Name = "Changed"
				raw, err := json.Marshal(changed)
				if err != nil {
					t.Fatal(err)
				}
				body = string(raw)
			}
			if tc.unwritable {
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(path, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			stub.good.Store(tc.indexes)

			req := httptest.NewRequest(http.MethodPost, tc.route, strings.NewReader(body))
			req.Host = "localhost:8080"
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			s.Handler().ServeHTTP(w, req)

			if w.Code < 400 {
				t.Fatalf("status %d, want the change refused", w.Code)
			}
			if s.off != officerBefore {
				t.Error("a different officer is answering")
			}
			if s.cfg.Profile.Name != cfg.Profile.Name || len(s.cfg.Knowledge) != passages {
				t.Errorf("the change stayed: %q, %d passages", s.cfg.Profile.Name, len(s.cfg.Knowledge))
			}
		})
	}
}

func TestConsoleHostNamesAsPeopleWriteThem(t *testing.T) {
	t.Setenv("HERALD_CONSOLE_HOSTS", "console.example:8443, other.example.")
	s, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	// An impossible port: Run returns at once, having noted the name it was given.
	_ = s.Run("ip6-localhost:-1")
	h := s.Handler()
	for host, want := range map[string]int{
		"ip6-localhost:8080":   http.StatusOK, // the console link printed for -addr
		"localhost.:8080":      http.StatusOK,
		"console.example:8443": http.StatusOK,
		"console.example":      http.StatusOK,
		"other.example:8080":   http.StatusOK,
		"rebound.example:8080": http.StatusForbidden,
		"":                     http.StatusForbidden,
	} {
		req := httptest.NewRequest(http.MethodGet, "/admin", nil)
		req.Host = host
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != want {
			t.Errorf("%q: status %d, want %d", host, w.Code, want)
		}
	}
}
