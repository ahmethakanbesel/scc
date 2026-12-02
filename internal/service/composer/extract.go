package composer

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/composer"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
)

var english = message.NewPrinter(language.English)

func asValidation(err error, target **jsonschema.ValidationError) bool { return errors.As(err, target) }

// extractJSON returns the single JSON object in a reply. One ```json fence is tolerated; anything else
// around the object is not.
func extractJSON(text string) (any, []composer.Problem) {
	t := strings.TrimSpace(text)
	if strings.HasPrefix(t, "```") {
		t = strings.TrimPrefix(strings.TrimPrefix(t, "```json"), "```")
		t = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(t), "```"))
	}
	dec := json.NewDecoder(strings.NewReader(t))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, []composer.Problem{composer.NewProblem("", composer.CodeNotJSON, "the answer is not a JSON object: "+err.Error(), nil)}
	}
	if dec.More() {
		return nil, []composer.Problem{composer.NewProblem("", composer.CodeNotJSON, "write exactly one JSON object and nothing after it", nil)}
	}
	if _, ok := v.(map[string]any); !ok {
		return nil, []composer.Problem{composer.NewProblem("", composer.CodeNotJSON, "the answer must be a JSON object", nil)}
	}
	return v, nil
}

// compileSchema compiles a JSON Schema given as a Go value.
func compileSchema(doc map[string]any) (*jsonschema.Schema, error) {
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	parsed, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	c := jsonschema.NewCompiler()
	c.AssertFormat()
	if err := c.AddResource("schema.json", parsed); err != nil {
		return nil, err
	}
	return c.Compile("schema.json")
}

// schemaProblems turns validation errors into problems with JSON pointer paths, one per failing leaf.
func schemaProblems(err error) []composer.Problem {
	var ve *jsonschema.ValidationError
	if !asValidation(err, &ve) {
		return []composer.Problem{composer.NewProblem("", composer.CodeSchema, err.Error(), nil)}
	}
	var out []composer.Problem
	var walk func(e *jsonschema.ValidationError)
	walk = func(e *jsonschema.ValidationError) {
		if len(e.Causes) == 0 {
			path := "/" + strings.Join(e.InstanceLocation, "/")
			if path == "/" {
				path = ""
			}
			out = append(out, composer.NewProblem(path, composer.CodeSchema, e.ErrorKind.LocalizedString(english), nil))
			return
		}
		for _, c := range e.Causes {
			walk(c)
		}
	}
	walk(ve)
	return dedupe(out)
}

func dedupe(ps []composer.Problem) []composer.Problem {
	seen := map[string]bool{}
	out := ps[:0]
	for _, p := range ps {
		k := p.Path + "|" + p.Message
		if !seen[k] {
			seen[k] = true
			out = append(out, p)
		}
	}
	return out
}
