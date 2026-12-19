// Package engine finds and describes the engines a user has registered. It knows
// nothing about any engine beyond its pluma-engine.json manifest.
package engine

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/PlumaCMS/cli/internal/spec"
)

const manifestName = "pluma-engine.json"

// Engine is a registered engine and its manifest.
type Engine struct {
	Dir      string              `json:"-"`
	Lang     string              `json:"lang"`
	Spec     string              `json:"specVersion"`
	Commands map[string][]string `json:"commands"`
	// Components the engine implements (CMP-4).
	Components []string `json:"components"`
}

// Load reads the manifest in dir.
func Load(dir string) (*Engine, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(filepath.Join(abs, manifestName))
	if err != nil {
		return nil, fmt.Errorf("%s is not an engine: %w", dir, err)
	}
	schemas, err := spec.Load()
	if err != nil {
		return nil, err
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err == nil {
		err = schemas.Engine.Validate(doc)
	}
	e := &Engine{Dir: abs}
	if err == nil {
		err = json.Unmarshal(raw, e)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Join(abs, manifestName), err)
	}
	if e.Spec != spec.Version {
		return nil, fmt.Errorf("engine %s targets spec %s; this pluma supports %s", e.Lang, e.Spec, spec.Version)
	}
	return e, nil
}

// Command returns the program and arguments for an engine command.
func (e *Engine) Command(name string, args []string) ([]string, error) {
	template, ok := e.Commands[name]
	if !ok {
		return nil, fmt.Errorf("the %s engine has no %s command", e.Lang, name)
	}
	argv := make([]string, 0, len(template)+len(args))
	for _, part := range template {
		argv = append(argv, strings.ReplaceAll(part, "{engine}", e.Dir))
	}
	return append(argv, args...), nil
}

// registry is the user's list of engine directories, keyed by lang.
func registry() (string, map[string]string, error) {
	dir := os.Getenv("PLUMA_CONFIG_DIR")
	if dir == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return "", nil, err
		}
		dir = filepath.Join(base, "pluma")
	}
	file := filepath.Join(dir, "engines.json")
	list := map[string]string{}
	raw, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return file, list, nil
	}
	if err == nil {
		err = json.Unmarshal(raw, &list)
	}
	if err != nil {
		return "", nil, fmt.Errorf("%s: %w", file, err)
	}
	return file, list, nil
}

// Add registers the engine in dir, replacing any other with the same lang.
func Add(dir string) (*Engine, error) {
	e, err := Load(dir)
	if err != nil {
		return nil, err
	}
	file, list, err := registry()
	if err != nil {
		return nil, err
	}
	list[e.Lang] = e.Dir
	raw, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return nil, err
	}
	return e, os.WriteFile(file, append(raw, '\n'), 0o644)
}

// List returns the registered engines as lang -> directory.
func List() (map[string]string, error) {
	_, list, err := registry()
	return list, err
}

// Find returns the engine for lang. An empty lang is allowed when only one is registered.
func Find(lang string) (*Engine, error) {
	list, err := List()
	if err != nil {
		return nil, err
	}
	var langs []string
	for l := range list {
		langs = append(langs, l)
	}
	sort.Strings(langs)
	switch {
	case len(langs) == 0:
		return nil, errors.New("no engine is registered; run `pluma engine add <engine directory>`")
	case lang == "" && len(langs) > 1:
		return nil, fmt.Errorf("choose an engine with --lang: %s", strings.Join(langs, ", "))
	case lang == "":
		lang = langs[0]
	}
	dir, ok := list[lang]
	if !ok {
		return nil, fmt.Errorf("no %q engine is registered; have: %s", lang, strings.Join(langs, ", "))
	}
	e, err := Load(dir)
	if err == nil && e.Lang != lang {
		err = fmt.Errorf("%s is now a %q engine; register it again", dir, e.Lang)
	}
	return e, err
}
