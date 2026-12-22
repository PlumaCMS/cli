package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func exists(dir, name string) bool {
	_, err := os.Stat(filepath.Join(dir, name))
	return err == nil
}

func TestConvertToPHPAndToStatic(t *testing.T) {
	site := jsonSite(t)
	content, _ := os.ReadFile(filepath.Join(site, "site.json"))

	// A plan lists the files and changes nothing.
	code, out, _ := plumaSplit("convert", "--to", "php", "--site", site, "--json")
	got := decode(t, out)
	if code != 0 || got["ok"] != true || len(got["changes"].([]any)) < 3 || exists(site, "composer.json") {
		t.Fatal("a plan must not write", code, out)
	}
	if !strings.Contains(out, "add --apply") {
		t.Fatal("the plan should say how to apply it", out)
	}

	if code, out, _ = plumaSplit("convert", "--to", "php", "--site", site, "--apply", "--no-install", "--json"); code != 0 || !exists(site, "composer.json") || !exists(site, "public/index.php") {
		t.Fatal(code, out)
	}
	if code, out, _ = plumaSplit("convert", "--to", "php", "--site", site, "--apply", "--json"); code != 0 || !strings.Contains(out, "already deployed") {
		t.Fatal("a second conversion is a no-op", code, out)
	}

	// To static: nothing is removed unless asked, and a plan changes nothing.
	if code, out, _ = plumaSplit("convert", "--to", "static", "--site", site, "--apply", "--json"); code != 0 || !exists(site, "composer.json") || !strings.Contains(out, "--remove-engine") {
		t.Fatal(code, out)
	}
	code, out, _ = plumaSplit("convert", "--to", "static", "--site", site, "--remove-engine", "--json")
	if code != 0 || !exists(site, "composer.json") || !strings.Contains(out, `"what": "remove"`) {
		t.Fatal(code, out)
	}
	// An edited entry point stays.
	if err := os.WriteFile(filepath.Join(site, "public/index.php"), []byte("<?php // mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out, _ = plumaSplit("convert", "--to", "static", "--site", site, "--remove-engine", "--apply", "--json"); code != 0 {
		t.Fatal(code, out)
	}
	if exists(site, "composer.json") || exists(site, "composer.lock") || exists(site, ".htaccess") || !exists(site, "public/index.php") {
		t.Fatal("the engine's files go, an edited one stays")
	}
	if after, _ := os.ReadFile(filepath.Join(site, "site.json")); string(after) != string(content) {
		t.Fatal("a conversion must not change site.json")
	}
	if code, out, _ := plumaSplit("validate", "--json", site); code != 0 && strings.Contains(out, "error") && !strings.Contains(out, "index.php") {
		t.Fatal(out)
	}
}

func TestConvertStaticRefusesForms(t *testing.T) {
	site := jsonSite(t)
	if err := os.WriteFile(filepath.Join(site, "content/contact.html"), []byte(`<pluma-form name="contact"></pluma-form>`), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, apply := range []string{"", "--apply"} {
		args := []string{"convert", "--to", "static", "--site", site, "--json"}
		if apply != "" {
			args = append(args, apply)
		}
		code, out, _ := plumaSplit(args...)
		got := decode(t, out)
		if code != 1 || got["ok"] != false || !strings.Contains(got["error"].(string), "content/contact.html") {
			t.Fatal(code, out)
		}
	}
}

func TestConvertKeepsAComposerFileWithOtherPackages(t *testing.T) {
	site := jsonSite(t)
	if code, out := pluma("create", "engine", "php", "--site", site, "--no-install"); code != 0 {
		t.Fatal(out)
	}
	raw, _ := os.ReadFile(filepath.Join(site, "composer.json"))
	edited := strings.Replace(string(raw), `"php": "^8.3",`, `"php": "^8.3",`+"\n    \"monolog/monolog\": \"^3\",", 1)
	if err := os.WriteFile(filepath.Join(site, "composer.json"), []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, _ := plumaSplit("convert", "--to", "static", "--site", site, "--remove-engine", "--apply", "--json")
	if code != 0 || !exists(site, "composer.json") || !strings.Contains(out, "other packages") {
		t.Fatal("a composer.json with other packages is kept", code, out)
	}
	if code, _, _ = plumaSplit("convert", "--to", "node", "--site", site, "--json"); code != 2 {
		t.Fatal("node has no engine yet")
	}
	if code, _, _ = plumaSplit("convert", "--to", "nope", "--site", site); code != 2 {
		t.Fatal("an unknown target must fail")
	}
}
