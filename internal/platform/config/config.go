// Package config loads service configuration from environment variables.
//
// Values are resolved in this order: the `default` tag (the dev value), the stage tag for the stage
// selected by APP_ENV (`test:"…"`, `prod:"…"`), then the environment. A variable that is set, even to an
// empty value, always wins, so an empty value can switch a feature off. Fields tagged
// `required:"prod"` must be set to a non-empty value in prod. Configuration structs may implement
// Validate for extra checks.
package config

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/caarlos0/env/v11"
)

// Stage is the deployment stage.
type Stage string

// Stages.
const (
	Dev  Stage = "dev"
	Test Stage = "test"
	Prod Stage = "prod"
)

// Validator is implemented by configuration structs with checks beyond required values.
type Validator interface {
	Validate(stage Stage) error
}

// Load fills cfg, a pointer to a struct, from environ (os.Environ format).
func Load(cfg any, environ []string) (Stage, error) {
	given := toMap(environ)
	vars := toMap(environ)
	stage := Stage(vars["APP_ENV"])
	if stage == "" {
		stage = Dev
	}
	if stage != Dev && stage != Test && stage != Prod {
		return "", fmt.Errorf("APP_ENV: unknown stage %q", stage)
	}

	fields, err := Fields(cfg)
	if err != nil {
		return "", err
	}
	for _, f := range fields {
		if _, set := vars[f.Name]; set {
			continue
		}
		if v, ok := f.Stages[stage]; ok {
			vars[f.Name] = v
		} else if f.HasDefault {
			vars[f.Name] = f.Default
		}
	}
	if err := env.ParseWithOptions(cfg, env.Options{Environment: vars}); err != nil {
		return "", err
	}

	var errs []error
	for _, f := range fields {
		if f.RequiredIn == stage && strings.TrimSpace(given[f.Name]) == "" {
			errs = append(errs, fmt.Errorf("%s is required in %s", f.Name, stage))
		}
	}
	if v, ok := cfg.(Validator); ok {
		if err := v.Validate(stage); err != nil {
			errs = append(errs, err)
		}
	}
	return stage, errors.Join(errs...)
}

// Field describes one environment variable of a configuration struct.
type Field struct {
	Name        string
	Default     string
	HasDefault  bool
	Stages      map[Stage]string
	RequiredIn  Stage
	Description string
}

// Fields lists the environment variables of cfg in declaration order, nested structs included.
func Fields(cfg any) ([]Field, error) {
	t := reflect.TypeOf(cfg)
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == nil || t.Kind() != reflect.Struct {
		return nil, errors.New("config: want a pointer to a struct")
	}
	var out []Field
	collect(t, &out)
	return out, nil
}

var durationType = reflect.TypeFor[time.Duration]()

func collect(t reflect.Type, out *[]Field) {
	for i := range t.NumField() {
		sf := t.Field(i)
		name, ok := sf.Tag.Lookup("env")
		if !ok {
			if sf.Type.Kind() == reflect.Struct && sf.Type != durationType {
				collect(sf.Type, out)
			}
			continue
		}
		name, _, _ = strings.Cut(name, ",")
		def, hasDef := sf.Tag.Lookup("default")
		f := Field{
			Name:        name,
			Default:     def,
			HasDefault:  hasDef,
			Stages:      map[Stage]string{},
			RequiredIn:  Stage(sf.Tag.Get("required")),
			Description: sf.Tag.Get("desc"),
		}
		for _, s := range []Stage{Test, Prod} {
			if v, ok := sf.Tag.Lookup(string(s)); ok {
				f.Stages[s] = v
			}
		}
		*out = append(*out, f)
	}
}

func toMap(environ []string) map[string]string {
	m := make(map[string]string, len(environ))
	for _, kv := range environ {
		k, v, ok := strings.Cut(kv, "=")
		if ok {
			m[k] = v
		}
	}
	return m
}
