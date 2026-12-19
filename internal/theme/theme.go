// Package theme brings a site's copy of the base theme up to date (THEME-SPEC.md,
// THM-17 to THM-19).
package theme

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/DevShedLabs/lwcms-cli/internal/migrate"
	"github.com/DevShedLabs/lwcms-cli/internal/scaffold"
)

//go:embed history.txt
var history string

// Options says how far an update may go.
type Options struct {
	Check bool // report only
	Force bool // also replace edited files, keeping a copy
	Now   time.Time
}

// Change is what happened, or with Check would happen, to one file.
type Change struct {
	File, What string
}

// layoutStart opens the layout file that `lw migrate` writes.
const layoutStart = "/* Layout only:"

const dark = "\n/* Dark values."

// Update replaces the base theme files the site lists. It never adds a file to the
// site's styles or scripts, and never reads or writes a file of the site's own.
func Update(dir string, o Options) ([]Change, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	raw, err := root.ReadFile("site.json")
	if err != nil {
		return nil, err
	}
	var site struct {
		Styles  []string `json:"styles"`
		Scripts []string `json:"scripts"`
	}
	if err := json.Unmarshal(raw, &site); err != nil {
		return nil, fmt.Errorf("site.json: %w", err)
	}
	listed := append(slices.Clone(site.Styles), site.Scripts...)

	// A migrated site has its own layout file in place of theme.css, and light tokens.
	migrated := false
	const layout = "public/assets/theme/layout.css"
	var layoutData []byte
	if slices.Contains(listed, "/assets/theme/layout.css") {
		layoutData, err = root.ReadFile(layout)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		migrated = bytes.HasPrefix(layoutData, []byte(layoutStart))
	}

	var changes []Change
	for _, name := range []string{"tokens.css", "theme.css", "menu.js", "scheme.js"} {
		if !slices.Contains(listed, "/assets/theme/"+name) {
			continue
		}
		current, err := scaffold.StarterFile("theme/" + name)
		if err != nil {
			return nil, err
		}
		if name == "tokens.css" && migrated {
			light, _, _ := bytes.Cut(current, []byte(dark))
			current = append(bytes.TrimRight(light, "\n"), '\n')
		}
		file := "public/assets/theme/" + name
		have, err := root.ReadFile(file)
		missing := errors.Is(err, fs.ErrNotExist)
		if err != nil && !missing {
			return nil, err
		}
		what := "updated"
		switch {
		case missing:
			what = "added, because site.json lists it"
		case hash(have) == hash(current):
			continue
		case !released(name, have) && !o.Force:
			changes = append(changes, Change{file, "skipped: it has been edited. Move your changes to custom.css, or use --force"})
			continue
		case !released(name, have):
			backup := path.Join(".lw-backup", o.Now.Format("20060102-150405"), name)
			what = "replaced; your edited copy is at " + backup
			if !o.Check {
				if err := write(root, backup, have); err != nil {
					return nil, err
				}
			}
		}
		if !o.Check {
			if err := write(root, file, current); err != nil {
				return nil, err
			}
		}
		changes = append(changes, Change{file, what})
	}

	if migrated {
		if added, count := topUp(layoutData, migrate.LayoutRules()); count > 0 {
			if !o.Check {
				if err := write(root, layout, added); err != nil {
					return nil, err
				}
			}
			changes = append(changes, Change{layout, fmt.Sprintf("added %d missing rules at the end; existing rules are unchanged", count)})
		}
	}
	return changes, nil
}

func hash(data []byte) string {
	return fmt.Sprintf("%x", sha256.Sum256(bytes.TrimRight(data, " \t\r\n")))
}

// released says whether data is this base file as some earlier version had it.
func released(name string, data []byte) bool {
	return strings.Contains(history, hash(data)+" "+name+"\n")
}

func write(root *os.Root, name string, data []byte) error {
	if err := root.MkdirAll(path.Dir(name), 0o755); err != nil {
		return err
	}
	return root.WriteFile(name, data, 0o644)
}
