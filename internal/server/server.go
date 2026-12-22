// Package server exposes the officer over HTTP: a chat API a website calls, an
// embeddable chat widget, a standalone test page, and a management console. It runs
// out of the box with no API keys (structured facts + verbatim retrieval), and lights
// up natural drafting + hosted embeddings when the relevant keys are present.
package server

import (
	"context"
	"encoding/json"
	"errors"
	htmltemplate "html/template"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	texttemplate "text/template"

	"github.com/MaxsysLab/herald/internal/config"
	"github.com/MaxsysLab/herald/internal/core"
	embedpkg "github.com/MaxsysLab/herald/internal/embed"
	"github.com/MaxsysLab/herald/internal/knowledge"
	"github.com/MaxsysLab/herald/internal/llm"
	"github.com/MaxsysLab/herald/internal/officer"
)

// Server holds the live configuration and the officer built from it.
type Server struct {
	mu      sync.RWMutex
	cfgPath string // where config is persisted; empty = in-memory only
	// listenHost is the name given to Run, which the console answers to.
	listenHost string
	cfg        *config.ProjectConfig
	off        *officer.Officer
	embedNm    string
	llmReady   bool

	dash   *htmltemplate.Template
	widget *texttemplate.Template
}

// New builds a Server from a config file. With no path it uses the built-in sample in
// memory; with a path that does not exist yet it writes the sample there. A file that
// exists but cannot be read is an error, so it is never overwritten.
func New(cfgPath string) (*Server, error) {
	var cfg *config.ProjectConfig
	if cfgPath != "" {
		c, err := config.Load(cfgPath)
		switch {
		case err == nil:
			cfg = c
		case !errors.Is(err, fs.ErrNotExist):
			return nil, err
		}
	}
	if cfg == nil {
		cfg = DefaultConfig()
		if cfgPath != "" {
			if err := cfg.Save(cfgPath); err != nil {
				return nil, err
			}
		}
	}
	s := &Server{
		cfgPath: cfgPath,
		cfg:     cfg,
		dash:    htmltemplate.Must(htmltemplate.New("dash").Parse(dashboardHTML)),
		widget:  texttemplate.Must(texttemplate.New("widget").Parse(widgetJS)),
	}
	if err := s.rebuild(); err != nil {
		return nil, err
	}
	return s, nil
}

// rebuild reconstructs the officer from the current config. Callers hold s.mu.
func (s *Server) rebuild() error {
	emb, err := embedpkg.Resolve(s.cfg.Embed)
	if err != nil {
		return err
	}
	store := knowledge.NewMemStore()
	retr := &knowledge.Retriever{Embedder: emb, Store: store}

	ps := make([]knowledge.Passage, len(s.cfg.Knowledge))
	copy(ps, s.cfg.Knowledge)
	for i := range ps {
		if ps[i].ID == "" {
			ps[i].ID = "kb-" + strconv.Itoa(i)
		}
	}
	if len(ps) > 0 {
		if err := retr.Index(context.Background(), ps); err != nil {
			return err
		}
	}

	llmc := resolveLLM(s.cfg.LLM)
	s.off = &officer.Officer{Profile: &s.cfg.Profile, Retriever: retr, LLM: llmc, MinScore: s.cfg.MinScore}
	s.embedNm = emb.Name()
	s.llmReady = llmc != nil
	return nil
}

// resolveLLM returns a live client, or nil when a keyed provider has no key — in which
// case the officer answers from retrieved text verbatim rather than failing.
func resolveLLM(cfg llm.ProviderConfig) llm.Client {
	c, err := llm.Resolve(cfg)
	if err != nil {
		return nil
	}
	keyed := cfg.Provider == "" || cfg.Provider == "groq" || cfg.Provider == "openai" || cfg.Provider == "grok"
	if oc, ok := c.(*llm.OpenAICompatClient); ok && oc.APIKey == "" && keyed {
		return nil
	}
	return c
}

// Handler returns the HTTP router.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.Redirect(w, r, "/admin", http.StatusFound)
			return
		}
		http.NotFound(w, r)
	})
	mux.HandleFunc("/admin", s.handleAdmin)
	mux.HandleFunc("/admin/config", s.handleConfigPost)
	mux.HandleFunc("/admin/knowledge", s.handleKnowledgePost)
	mux.HandleFunc("/api/chat", s.cors(s.handleChat))
	mux.HandleFunc("/api/greeting", s.cors(s.handleGreeting))
	mux.HandleFunc("/widget.js", s.handleWidgetJS)
	mux.HandleFunc("/widget", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(chatPageHTML))
	})
	return mux
}

// Run starts the HTTP server.
func (s *Server) Run(addr string) error {
	// The console link printed for this address has to open.
	s.listenHost = hostName(addr)
	srv := &http.Server{Addr: addr, Handler: s.Handler()}
	return srv.ListenAndServe()
}

// cors allows the chat API to be called from an embedded widget on another origin.
func (s *Server) cors(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "POST, GET, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		h(w, r)
	}
}

type chatRequest struct {
	Message string `json:"message"`
}

type citationDTO struct {
	Source string  `json:"source"`
	Quote  string  `json:"quote"`
	Score  float64 `json:"score"`
}

type escalationDTO struct {
	Reason  string `json:"reason"`
	Contact string `json:"contact"`
	Summary string `json:"summary"`
}

type chatReplyDTO struct {
	Verdict    string         `json:"verdict"`
	Text       string         `json:"text"`
	Citations  []citationDTO  `json:"citations,omitempty"`
	Escalation *escalationDTO `json:"escalation,omitempty"`
}

func (s *Server) handleChat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var req chatRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	s.mu.RLock()
	off := s.off
	s.mu.RUnlock()

	reply, err := off.Answer(r.Context(), core.Query{Text: req.Message, Channel: core.ChannelWebChat})
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	writeJSON(w, toDTO(reply))
}

func (s *Server) handleGreeting(w http.ResponseWriter, _ *http.Request) {
	s.mu.RLock()
	off := s.off
	s.mu.RUnlock()
	writeJSON(w, map[string]string{"greeting": off.Greeting()})
}

func (s *Server) handleAdmin(w http.ResponseWriter, r *http.Request) {
	// The page carries the whole configuration, so a domain pointed at this machine
	// must not be able to read it either.
	if !s.consoleHost(r.Host) {
		http.Error(w, "the console is not served under this host name; list it in HERALD_CONSOLE_HOSTS", http.StatusForbidden)
		return
	}
	s.mu.RLock()
	cfg := s.cfg
	pretty, _ := json.MarshalIndent(cfg, "", "  ")
	data := map[string]any{
		"BusinessName": cfg.Profile.Name,
		"OfficerName":  s.off.Name(),
		"ConfigJSON":   string(pretty),
		"KBCount":      len(cfg.Knowledge),
		"MinScore":     cfg.MinScore,
		"EmbedName":    s.embedNm,
		"LLMReady":     s.llmReady,
		"LLMMode":      llmMode(s.llmReady),
		"Base":         baseURL(r),
	}
	s.mu.RUnlock()

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := s.dash.Execute(w, data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func (s *Server) handleConfigPost(w http.ResponseWriter, r *http.Request) {
	if !s.allowWrite(w, r) {
		return
	}
	var cfg config.ProjectConfig
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&cfg); err != nil {
		http.Error(w, "invalid JSON: "+err.Error(), http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	restore := s.snapshot()
	s.cfg = &cfg
	if err := s.rebuild(); err != nil {
		restore()
		http.Error(w, "rebuild failed: "+err.Error(), http.StatusBadRequest)
		return
	}
	if !s.saveOrUndo(w, restore) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleKnowledgePost(w http.ResponseWriter, r *http.Request) {
	if !s.allowWrite(w, r) {
		return
	}
	var p knowledge.Passage
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&p); err != nil || p.Text == "" {
		http.Error(w, "need {source, text}", http.StatusBadRequest)
		return
	}
	if p.Source == "" {
		p.Source = "kb:added"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	restore := s.snapshot()
	s.cfg.Knowledge = append(s.cfg.Knowledge, p)
	if err := s.rebuild(); err != nil {
		restore()
		http.Error(w, "index failed: "+err.Error(), http.StatusInternalServerError)
		return
	}
	if !s.saveOrUndo(w, restore) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleWidgetJS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	// {{.Base}} is emitted as a quoted JS string literal (var BASE={{.Base}};).
	_ = s.widget.Execute(w, map[string]any{"Base": jsString(baseURL(r))})
}

// allowWrite refuses a change that did not come from the console's own page. The
// console has no sign-in, so without this any web page open in the same browser
// could post to it. When it refuses, it has already answered the request.
func (s *Server) allowWrite(w http.ResponseWriter, r *http.Request) bool {
	refuse := func(status int, why string) bool {
		http.Error(w, why, status)
		return false
	}
	if r.Method != http.MethodPost {
		return refuse(http.StatusMethodNotAllowed, "POST only")
	}
	if !s.consoleHost(r.Host) {
		return refuse(http.StatusForbidden, "changes are not accepted under this host name; list it in HERALD_CONSOLE_HOSTS")
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		if u, err := url.Parse(origin); err != nil || !strings.EqualFold(u.Host, r.Host) {
			return refuse(http.StatusForbidden, "changes are accepted only from the console's own page")
		}
	}
	// Another site's page cannot send this content type without this server agreeing.
	if kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || kind != "application/json" {
		return refuse(http.StatusUnsupportedMediaType, "send the change as application/json")
	}
	return true
}

// consoleHost reports whether the console answers to this Host header. Anyone can
// point a domain name at this machine, so only localhost, plain IP addresses, the
// name Herald was told to listen on and the names the owner lists in
// HERALD_CONSOLE_HOSTS qualify.
func (s *Server) consoleHost(hostport string) bool {
	host := hostName(hostport)
	if host == "" {
		return false
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || net.ParseIP(host) != nil || host == s.listenHost {
		return true
	}
	for _, name := range strings.Split(os.Getenv("HERALD_CONSOLE_HOSTS"), ",") {
		if hostName(name) == host {
			return true
		}
	}
	return false
}

// hostName is the name in a host or host:port: in lower case, without the port, the
// brackets of an IPv6 address or the dot that may end a name.
func hostName(hostport string) string {
	hostport = strings.TrimSpace(hostport)
	host, _, err := net.SplitHostPort(hostport)
	if err != nil {
		host = strings.Trim(hostport, "[]")
	}
	return strings.ToLower(strings.TrimSuffix(host, "."))
}

// snapshot returns a function that puts the configuration and the officer back as
// they are now. Nothing is built again, so going back cannot fail. Callers hold s.mu.
func (s *Server) snapshot() (restore func()) {
	cfg, passages := s.cfg, s.cfg.Knowledge
	off, embedNm, llmReady := s.off, s.embedNm, s.llmReady
	return func() {
		s.cfg, cfg.Knowledge = cfg, passages
		s.off, s.embedNm, s.llmReady = off, embedNm, llmReady
	}
}

// saveOrUndo writes the current config to its file, if it has one. When the write
// fails it undoes the change, so that Herald keeps saying what a restart would load,
// answers the request and returns false. Callers hold s.mu.
func (s *Server) saveOrUndo(w http.ResponseWriter, undo func()) bool {
	if s.cfgPath == "" {
		return true
	}
	err := s.cfg.Save(s.cfgPath)
	if err == nil {
		return true
	}
	undo()
	http.Error(w, "not saved, nothing changed: "+err.Error(), http.StatusInternalServerError)
	return false
}

func toDTO(r core.Reply) chatReplyDTO {
	dto := chatReplyDTO{Verdict: string(r.Verdict), Text: r.Text}
	for _, c := range r.Citations {
		dto.Citations = append(dto.Citations, citationDTO{Source: c.Source, Quote: c.Quote, Score: c.Score})
	}
	if r.Escalation != nil {
		dto.Escalation = &escalationDTO{Reason: r.Escalation.Reason, Contact: r.Escalation.Contact, Summary: r.Escalation.Summary}
	}
	return dto
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func baseURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if p := r.Header.Get("X-Forwarded-Proto"); p != "" {
		scheme = p
	}
	return scheme + "://" + r.Host
}

func llmMode(ready bool) string {
	if ready {
		return "drafting"
	}
	return "verbatim (no key)"
}

// jsString returns s as a safely-quoted JavaScript string literal.
func jsString(s string) string { b, _ := json.Marshal(s); return string(b) }
