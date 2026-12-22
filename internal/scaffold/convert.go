package scaffold

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"slices"
	"strings"
)

// Change is one file a conversion adds, removes or leaves.
type Change struct {
	File string `json:"file"`
	What string `json:"what"` // add, remove or keep
	Why  string `json:"why,omitempty"`
}

// HasEngine reports whether the site is deployed with the PHP engine: its composer.json names it.
func HasEngine(dir string) bool {
	s, err := open(dir)
	if err != nil {
		return false
	}
	defer s.root.Close()
	raw, err := s.root.ReadFile("composer.json")
	if err != nil {
		return false
	}
	var m struct{ Require map[string]string }
	return json.Unmarshal(raw, &m) == nil && m.Require["plumacms/engine-php"] != ""
}

// PlanEngine lists what adding the engine would write, and writes nothing.
func PlanEngine(dir, lang string) ([]Change, error) {
	s, err := open(dir)
	if err != nil {
		return nil, err
	}
	defer s.root.Close()
	write, err := s.planEngine(lang)
	if err != nil {
		return nil, err
	}
	var plan []Change
	for _, f := range write {
		plan = append(plan, Change{File: f.rel, What: "add"})
	}
	return plan, nil
}

// EngineRemoval lists the engine's deployment files and, for each, whether pluma wrote it and so may
// remove it. A file that was edited, or that holds more than pluma put there, is kept.
func EngineRemoval(dir string) ([]Change, error) {
	s, err := open(dir)
	if err != nil {
		return nil, err
	}
	defer s.root.Close()
	var name string
	if raw, ok := s.site.Values["name"]; ok {
		_ = json.Unmarshal(raw, &name)
	}
	made, err := engineFiles(SiteOptions{Name: name, Engine: "php"})
	if err != nil {
		return nil, err
	}
	var plan []Change
	for _, f := range made {
		old, err := s.root.ReadFile(f.rel)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			continue
		case err != nil:
			return nil, err
		case f.rel == "composer.json":
			if why := unsafeComposer(old); why != "" {
				plan = append(plan, Change{f.rel, "keep", why})
				continue
			}
		case !bytes.Equal(old, f.data) && !bytes.Contains(old, []byte(generated)) && !bytes.Contains(old, []byte(oldGenerated)):
			plan = append(plan, Change{f.rel, "keep", "it was edited, or pluma did not write it"})
			continue
		}
		plan = append(plan, Change{File: f.rel, What: "remove"})
		if f.rel == "composer.json" {
			if _, err := s.root.Lstat("composer.lock"); err == nil {
				plan = append(plan, Change{File: "composer.lock", What: "remove", Why: "it belongs to composer.json"})
			}
		}
	}
	return plan, nil
}

// unsafeComposer says why a composer.json holds more than the engine entry pluma writes.
func unsafeComposer(raw []byte) string {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return "it is not valid JSON"
	}
	for key := range m {
		if !slices.Contains([]string{"name", "description", "type", "license", "require", "repositories", "config"}, key) {
			return "it has settings of its own (" + key + ")"
		}
	}
	var req map[string]string
	_ = json.Unmarshal(m["require"], &req)
	for name := range req {
		if name != "php" && name != "plumacms/engine-php" {
			return "it requires other packages (" + name + ")"
		}
	}
	var name string
	_ = json.Unmarshal(m["name"], &name)
	if !strings.HasPrefix(name, "pluma-site/") {
		return "it is not named by pluma"
	}
	return ""
}

// RemoveEngine removes the files EngineRemoval marked for removal, and returns them. vendor/ is left alone.
func RemoveEngine(dir string, plan []Change) ([]string, error) {
	s, err := open(dir)
	if err != nil {
		return nil, err
	}
	defer s.root.Close()
	var removed []string
	for _, c := range plan {
		if c.What != "remove" {
			continue
		}
		if err := s.root.Remove(c.File); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return removed, err
		}
		removed = append(removed, c.File)
	}
	return removed, nil
}
