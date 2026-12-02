package settings

import (
	"errors"
	"slices"
	"strings"
	"time"
)

// Supported content languages. Adding one needs prompts that speak it and catalog examples only.
var Supported = []string{"tr", "en"}

// Settings of one tenant.
type Settings struct {
	Languages  []string
	Fallback   string
	Timezone   string
	QuietStart string // "HH:MM" or empty
	QuietEnd   string
	Version    int
}

// Default settings for a new tenant.
func Default() Settings {
	return Settings{Languages: []string{"tr", "en"}, Fallback: "tr", Timezone: "Europe/Istanbul"}
}

// Errors.
var (
	ErrVersion    = errors.New("settings were changed by someone else")
	ErrNotAllowed = errors.New("only admins can change settings")
)

// InvalidError lists what is wrong, as codes for the UI.
type InvalidError struct{ Codes []string }

func (e *InvalidError) Error() string { return "invalid settings: " + strings.Join(e.Codes, ", ") }

// Validate checks the settings.
func (s Settings) Validate() error {
	var codes []string
	if len(s.Languages) == 0 {
		codes = append(codes, "languages_required")
	}
	for _, l := range s.Languages {
		if !slices.Contains(Supported, l) {
			codes = append(codes, "language_unsupported")
		}
	}
	if !slices.Contains(s.Languages, s.Fallback) {
		codes = append(codes, "fallback_not_enabled")
	}
	if _, err := time.LoadLocation(s.Timezone); err != nil || s.Timezone == "" {
		codes = append(codes, "timezone_unknown")
	}
	if (s.QuietStart == "") != (s.QuietEnd == "") {
		codes = append(codes, "quiet_hours_incomplete")
	}
	if len(codes) > 0 {
		return &InvalidError{Codes: codes}
	}
	return nil
}
