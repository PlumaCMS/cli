package theme

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DevShedLabs/lwcms-cli/internal/scaffold"
)

func site(t *testing.T, config string, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	files["site.json"] = config
	for name, data := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func read(t *testing.T, dir, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

const at = "public/assets/theme/"

func TestUpdateKeepsEdits(t *testing.T) {
	current, err := scaffold.StarterFile("theme/theme.css")
	if err != nil {
		t.Fatal(err)
	}
	// An untouched old release, as far as the history knows.
	old := ".site {}\n"
	history += hash([]byte(old)) + " theme.css\n"
	config := `{"styles":["/assets/theme/tokens.css","/assets/theme/theme.css","/assets/theme/custom.css"]}`
	dir := site(t, config, map[string]string{at + "theme.css": old, at + "tokens.css": ":root { --mine: 1; }", at + "custom.css": "a {}"})

	changes, err := Update(dir, Options{Check: true})
	if err != nil || len(changes) != 2 || read(t, dir, at+"theme.css") != old {
		t.Fatalf("check: %+v %v", changes, err)
	}
	if _, err := Update(dir, Options{}); err != nil {
		t.Fatal(err)
	}
	if read(t, dir, at+"theme.css") != string(current) || read(t, dir, at+"tokens.css") != ":root { --mine: 1; }" || read(t, dir, at+"custom.css") != "a {}" {
		t.Fatal("an old file is replaced, an edited one and the site's own are not")
	}
	// menu.js is not listed, so it is not added (THM-10).
	if _, err := os.Stat(filepath.Join(dir, at+"menu.js")); err == nil {
		t.Error("an unlisted file was added")
	}
	now := time.Date(2026, 12, 18, 1, 2, 3, 0, time.UTC)
	if _, err := Update(dir, Options{Force: true, Now: now}); err != nil {
		t.Fatal(err)
	}
	if read(t, dir, ".lw-backup/20261218-010203/tokens.css") != ":root { --mine: 1; }" {
		t.Error("no copy of the edited file")
	}
	if changes, err := Update(dir, Options{}); err != nil || len(changes) != 0 {
		t.Errorf("a second update changes nothing: %+v %v", changes, err)
	}
}

func TestUpdateMigratedLayout(t *testing.T) {
	layout := "/* Layout only: x */\n.collection-home {\n\tcolor: red;\n}\n@media (min-width: 48rem) {\n.with-sidebar { gap: 0; }\n}\n"
	dir := site(t, `{"styles":["/assets/theme/layout.css"]}`, map[string]string{at + "layout.css": layout})
	changes, err := Update(dir, Options{})
	if err != nil || len(changes) != 1 {
		t.Fatalf("%+v %v", changes, err)
	}
	got := read(t, dir, at+"layout.css")
	if !strings.HasPrefix(got, strings.TrimRight(layout, "\n")) || strings.Count(got, ".collection-home {") != 1 ||
		!strings.Contains(got, ".filter {") || strings.Contains(got, "text-overflow: ellipsis") {
		t.Errorf("layout:\n%s", got)
	}
	if changes, err := Update(dir, Options{}); err != nil || len(changes) != 0 {
		t.Errorf("a second update changes nothing: %+v %v", changes, err)
	}
}
