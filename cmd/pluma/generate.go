package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"time"

	"github.com/PlumaCMS/cli/internal/generate"
	"github.com/PlumaCMS/cli/internal/validate"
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
	force := flags.Bool("force", false, "replace a file that pluma did not write")
	asJSON := flags.Bool("json", false, "print the result as JSON")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() > 0 {
		fmt.Fprint(errOut, usage)
		return 2
	}
	made, findings, err := run(*site, time.Now(), *force)
	if errors.Is(err, generate.ErrInvalid) && *asJSON {
		printJSON(out, result{Command: "generate " + kind, Site: *site, Error: err.Error(), Findings: errorFindings(findings)})
		return 1
	}
	if errors.Is(err, generate.ErrInvalid) {
		for _, f := range findings {
			if f.Severity == validate.Error {
				fmt.Fprintf(errOut, "error   %s  [%s] %s\n", f.File, f.Rule, f.Message)
			}
		}
		fmt.Fprintln(errOut, "pluma:", err)
		return 1
	}
	if err != nil {
		return fail(out, errOut, *asJSON, "generate "+kind, err, 2)
	}
	if *asJSON {
		res := result{Command: "generate " + kind, OK: true, Site: *site, Files: []string{made.File}}
		if kind == "sitemap" {
			res.Counts = map[string]int{"urls": made.Count}
		}
		if u, err := url.Parse(made.Base); err == nil && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1") {
			res.Warnings = append(res.Warnings, "PLUMA_SITE_URL is a local address; set the public URL before deploying this file")
		}
		printJSON(out, res)
		return 0
	}
	fmt.Fprintf(out, "wrote %s for %s\n", made.File, made.Base)
	if kind == "sitemap" {
		fmt.Fprintf(out, "%d URLs listed\n", made.Count)
	}
	if u, err := url.Parse(made.Base); err == nil && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1") {
		fmt.Fprintln(out, "warning: PLUMA_SITE_URL is a local address; set the public URL before deploying this file")
	}
	if u, err := url.Parse(made.Base); err == nil && kind == "robots" && u.Path != "/" {
		fmt.Fprintln(out, "warning: crawlers read robots.txt only at the root of a host, not in a subdirectory")
	}
	return 0
}
