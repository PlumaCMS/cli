package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"time"

	"github.com/DevShedLabs/lwcms-cli/internal/generate"
	"github.com/DevShedLabs/lwcms-cli/internal/validate"
)

type generator func(dir string, now time.Time, force bool) (*generate.Result, []validate.Finding, error)

func generateFile(kind string, args []string, out, errOut io.Writer) int {
	run := map[string]generator{"sitemap": generate.Sitemap, "robots": generate.Robots}[kind]
	if run == nil {
		fmt.Fprint(errOut, usage)
		return 2
	}
	flags := flag.NewFlagSet("generate "+kind, flag.ContinueOnError)
	flags.SetOutput(errOut)
	site := flags.String("site", ".", "site directory")
	force := flags.Bool("force", false, "replace a file that lw did not write")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() > 0 {
		fmt.Fprint(errOut, usage)
		return 2
	}
	result, findings, err := run(*site, time.Now(), *force)
	if errors.Is(err, generate.ErrInvalid) {
		for _, f := range findings {
			if f.Severity == validate.Error {
				fmt.Fprintf(errOut, "error   %s  [%s] %s\n", f.File, f.Rule, f.Message)
			}
		}
		fmt.Fprintln(errOut, "lw:", err)
		return 1
	}
	if err != nil {
		fmt.Fprintln(errOut, "lw:", err)
		return 2
	}
	fmt.Fprintf(out, "wrote %s for %s\n", result.File, result.Base)
	if kind == "sitemap" {
		fmt.Fprintf(out, "%d URLs listed\n", result.Count)
	}
	if u, err := url.Parse(result.Base); err == nil && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1") {
		fmt.Fprintln(out, "warning: site.url is a local address; set the public URL before deploying this file")
	}
	if u, err := url.Parse(result.Base); err == nil && kind == "robots" && u.Path != "/" {
		fmt.Fprintln(out, "warning: crawlers read robots.txt only at the root of a host, not in a subdirectory")
	}
	return 0
}
