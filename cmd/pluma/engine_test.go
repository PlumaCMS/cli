package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func pluma(args ...string) (int, string) {
	var out bytes.Buffer
	code := run(args, &out, &out)
	return code, out.String()
}

func fakeEngine(t *testing.T, lang string) string {
	dir := t.TempDir()
	manifest := `{"lang":"` + lang + `","specVersion":"0.1","commands":{"link":["echo","` + lang + `","{engine}"],"build":["echo","built"],"serve":["false"]}}`
	if err := os.WriteFile(filepath.Join(dir, "pluma-engine.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestEngines(t *testing.T) {
	t.Setenv("PLUMA_CONFIG_DIR", t.TempDir())
	site := filepath.Join(t.TempDir(), "site")
	if code, out := pluma("create", "site", site, "--name", "N", "--description", "D"); code != 0 {
		t.Fatal(out)
	}
	if code, out := pluma("link", site, "u"); code != 2 || !strings.Contains(out, "engine add") {
		t.Fatal(code, out)
	}
	php := fakeEngine(t, "php")
	if code, out := pluma("engine", "add", php); code != 0 {
		t.Fatal(out)
	}
	if code, out := pluma("link", site, "u"); code != 0 || out != "php "+php+" "+site+" u\n" {
		t.Fatalf("%d %q", code, out)
	}
	if code, _ := pluma("serve", site); code != 1 {
		t.Fatal("the engine's exit status must be returned", code)
	}
	pluma("engine", "add", fakeEngine(t, "go"))
	if code, out := pluma("link", site, "u"); code != 2 || !strings.Contains(out, "--lang") {
		t.Fatal(code, out)
	}
	for _, args := range [][]string{{"--lang=go", "link", site, "u"}, {"--lang", "go", "link", site, "u"}} {
		if code, out := pluma(args...); code != 0 || !strings.HasPrefix(out, "go ") {
			t.Fatal(code, out)
		}
	}
	if code, _ := pluma("--lang=rust", "link", site, "u"); code != 2 {
		t.Fatal("unknown engine must fail")
	}
	if err := os.WriteFile(filepath.Join(site, "content/stray.html"), []byte("<p></p>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out := pluma("--lang=php", "build", site, "o"); code != 1 || strings.Contains(out, "built\n") && !strings.Contains(out, "not built") {
		t.Fatal("an invalid site must not build", code, out)
	}
}
