// Package composer turns a brief into a campaign plan and writes content with an LLM. Every reply is
// checked in Go (JSON Schema, then domain rules); failures go back to the model with their JSON paths
// (DECISIONS.md, 7). It never sees customer data (DECISIONS.md, 28).
package composer
