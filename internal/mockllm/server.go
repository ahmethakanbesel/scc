package mockllm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
)

// Scenarios (docs/llm.md, Mock LLM). Tests pick one with the X-Mock-Scenario header.
const (
	Valid       = "valid"
	InvalidJSON = "invalid_json"
	SchemaError = "schema_error"
	Refusal     = "refusal"
	Slow        = "slow"
)

type request struct {
	Model    string          `json:"model"`
	System   json.RawMessage `json:"system"`
	Messages []struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	} `json:"messages"`
	Stream bool `json:"stream"`
}

// text flattens a string or a list of text blocks.
func text(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var blocks []struct {
		Text string `json:"text"`
	}
	_ = json.Unmarshal(raw, &blocks)
	var b strings.Builder
	for _, bl := range blocks {
		b.WriteString(bl.Text)
	}
	return b.String()
}

// Server imitates POST /v1/messages.
type Server struct {
	cfg   *Config
	sleep func(ctx context.Context, d time.Duration) error
}

// NewServer returns the mock.
func NewServer(cfg *Config) *Server {
	return &Server{cfg: cfg, sleep: func(ctx context.Context, d time.Duration) error {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-t.C:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}}
}

// Handler returns the HTTP handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/messages", s.messages)
	return mux
}

func (s *Server) messages(w http.ResponseWriter, r *http.Request) {
	var req request
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_request_error", err.Error())
		return
	}
	if len(req.Messages) == 0 {
		writeErr(w, http.StatusBadRequest, "invalid_request_error", "messages: at least one message is required")
		return
	}
	scenario := r.Header.Get("X-Mock-Scenario")
	if scenario == "" {
		scenario = s.cfg.DefaultScenario
	}
	system := text(req.System)
	first := text(req.Messages[0].Content)
	retry := len(req.Messages) > 1 // the composer appends its reply and a retry message

	if scenario == Slow {
		if err := s.sleep(r.Context(), 10*time.Minute); err != nil {
			return
		}
	}
	stop, reply := "end_turn", ""
	switch {
	case scenario == Refusal:
		stop = "refusal"
	case strings.Contains(system, "prompt: plan_revision"):
		reply = planRevisionReply(first, scenario, retry)
	case strings.Contains(system, "prompt: content_revision"):
		reply = contentRevisionReply(first, scenario, retry)
	case strings.Contains(system, "prompt: plan_extraction"):
		reply = planReply(first, scenario, retry)
	case strings.Contains(system, "prompt: content_generation"):
		reply = contentReply(first, scenario, retry)
	default:
		reply = "Hello from the mock LLM."
	}
	inTokens := (utf8.RuneCountInString(system) + utf8.RuneCountInString(first)) / 4
	outTokens := max(utf8.RuneCountInString(reply)/4, 1)
	if req.Stream {
		s.stream(w, r, req.Model, reply, stop, inTokens, outTokens)
		return
	}
	content := []map[string]any{}
	if reply != "" {
		content = append(content, map[string]any{"type": "text", "text": reply})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id": "msg_mock", "type": "message", "role": "assistant", "model": req.Model, "content": content,
		"stop_reason": stop, "stop_sequence": nil,
		"usage": map[string]any{"input_tokens": inTokens, "output_tokens": outTokens, "cache_read_input_tokens": 0, "cache_creation_input_tokens": 0},
	})
}

func (s *Server) stream(w http.ResponseWriter, r *http.Request, model, reply, stop string, inTokens, outTokens int) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	flusher, _ := w.(http.Flusher)
	send := func(event string, data any) {
		b, _ := json.Marshal(data)
		_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, b)
		if flusher != nil {
			flusher.Flush()
		}
	}
	usage := map[string]any{"input_tokens": inTokens, "output_tokens": 1, "cache_read_input_tokens": 0, "cache_creation_input_tokens": 0}
	send("message_start", map[string]any{"type": "message_start", "message": map[string]any{
		"id": "msg_mock", "type": "message", "role": "assistant", "model": model, "content": []any{}, "stop_reason": nil, "usage": usage,
	}})
	if reply != "" {
		send("content_block_start", map[string]any{"type": "content_block_start", "index": 0, "content_block": map[string]any{"type": "text", "text": ""}})
		runes := []rune(reply)
		for i := 0; i < len(runes); i += 12 {
			chunk := string(runes[i:min(i+12, len(runes))])
			send("content_block_delta", map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "text_delta", "text": chunk}})
			if err := s.sleep(r.Context(), s.cfg.TokenDelay); err != nil {
				return
			}
		}
		send("content_block_stop", map[string]any{"type": "content_block_stop", "index": 0})
	}
	send("message_delta", map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": stop, "stop_sequence": nil}, "usage": map[string]any{"output_tokens": outTokens}})
	send("message_stop", map[string]any{"type": "message_stop"})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, typ, msg string) {
	writeJSON(w, status, map[string]any{"type": "error", "error": map[string]any{"type": typ, "message": msg}})
}
