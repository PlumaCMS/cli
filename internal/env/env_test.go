package env

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"testing"
)

func TestSharedCases(t *testing.T) {
	spec := os.Getenv("PLUMA_SPEC")
	if spec == "" {
		t.Skip("PLUMA_SPEC is not set")
	}
	data, err := os.ReadFile(filepath.Join(spec, "conformance", "env.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name, Input string
		Values      map[string]string
		Line        int
	}
	if err := json.Unmarshal(data, &cases); err != nil || len(cases) == 0 {
		t.Fatal("no cases", err)
	}
	for _, c := range cases {
		got, err := Parse([]byte(c.Input))
		var bad *Error
		if c.Line > 0 {
			if !errors.As(err, &bad) || bad.Line != c.Line {
				t.Errorf("%s: want an error on line %d, got %v", c.Name, c.Line, err)
			}
		} else if err != nil || !maps.Equal(got, c.Values) {
			t.Errorf("%s: got %q, %v", c.Name, got, err)
		}
	}
}
