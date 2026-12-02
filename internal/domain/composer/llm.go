package composer

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
)

// Role of a message.
type Role string

// Message is one turn of the conversation.
type Message struct {
	Role Role
	Text string
}

// Request is one LLM call.
type Request struct {
	Model     string
	Effort    string
	MaxTokens int64
	System    string
	Messages  []Message
	// Scenario selects a mock LLM scenario (tests and demos only).
	Scenario string
	// Call describes the call for the log.
	Call CallInfo
}

// CallInfo identifies a call in llm_calls.
type CallInfo struct {
	CampaignID    *uuid.UUID
	PromptID      string
	PromptVersion int
	TemplateHash  string
	SchemaHash    string
	InputVars     map[string]any
	Attempt       int
}

// Stop reasons we handle.
const (
	StopEndTurn   = "end_turn"
	StopMaxTokens = "max_tokens"
	StopRefusal   = "refusal"
)

// Response is a finished reply.
type Response struct {
	Text            string
	StopReason      string
	Model           string // the model that answered (a fallback shows here)
	InputTokens     int64
	OutputTokens    int64
	CacheReadTokens int64
	Latency         time.Duration
	TTFT            time.Duration
}

// Errors reported to callers.
var (
	ErrRefused   = errors.New("the model declined the request")
	ErrTruncated = errors.New("the reply was cut off")
	ErrInvalid   = errors.New("the reply did not pass the checks")
	// ErrUnavailable is returned while the LLM's circuit breaker is open.
	ErrUnavailable = errors.New("the LLM provider is unavailable")
)

// IsModelError reports whether err means the model's reply couldn't be used (as opposed to the
// provider being unreachable).
func IsModelError(err error) bool {
	return errors.Is(err, ErrRefused) || errors.Is(err, ErrTruncated) || errors.Is(err, ErrInvalid)
}

// LLM is the provider interface; adapters live in api/llm/* (DECISIONS.md, 9).
type LLM interface {
	Generate(ctx context.Context, req Request) (Response, error)
	Stream(ctx context.Context, req Request, onText func(string) error) (Response, error)
}

// Roles.
const (
	User      Role = "user"
	Assistant Role = "assistant"
)
