package validate

import (
	"bytes"
	"io/fs"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	secretKey   = regexp.MustCompile(`(?i)(secret|passw(or)?d|api[_-]?key|private[_-]?key|(access|auth)[_-]?token|^(key|token)$)`)
	secretValue = regexp.MustCompile(`^(sk_(live|test)_\w+|re_\w{20,}|SG\.[\w-]{16,}\.[\w-]{16,}|AKIA[0-9A-Z]{16})$|-----BEGIN [A-Z ]*PRIVATE KEY-----`)
)

// secretFile reports whether a file name is one that holds secrets.
func secretFile(name string) bool {
	return name == "server.json" || name == ".env" || strings.HasPrefix(name, ".env.") && name != ".env.example"
}

// checkSecrets applies SEC-1, SEC-3 and SEC-4.
func (c *checker) checkSecrets() {
	c.findSecrets("", "", c.site)

	public := filepath.Join(c.root, "public")
	filepath.WalkDir(public, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && (secretFile(d.Name()) || d.Name() == "site.json") {
			rel, _ := filepath.Rel(c.root, p)
			c.fail(filepath.ToSlash(rel), "SEC-3", "%s must never be in the public directory", d.Name())
		}
		return nil
	})

	// Without git, or outside a repository, there is nothing to ask. The site's own
	// git settings must not be able to run a program.
	out, err := exec.Command("git", "-c", "core.fsmonitor=false", "-C", c.root, "ls-files", "-z", "--", ".").Output()
	if err != nil {
		return
	}
	for _, name := range bytes.Split(out, []byte{0}) {
		if secretFile(path.Base(string(name))) {
			c.fail(string(name), "SEC-4", "this file is in Git; remove it, ignore it and change every secret in it, because history keeps them")
		}
	}
}

func (c *checker) findSecrets(at, key string, v any) {
	switch v := v.(type) {
	case object:
		// Term and option keys are slugs chosen by the author.
		if key == "terms" || key == "options" || key == "redirects" {
			return
		}
		for _, k := range keys(v) {
			c.findSecrets(at+"/"+k, k, v[k])
		}
	case []any:
		for _, item := range v {
			c.findSecrets(at, key, item)
		}
	case string:
		if secretValue.MatchString(v) || v != "" && !strings.HasPrefix(key, "/") && secretKey.MatchString(key) {
			c.fail("site.json", "SEC-1", "%s looks like a secret; keep it in the server configuration, and change it if it was ever committed", at)
		}
	}
}
