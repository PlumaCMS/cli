package main

import (
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/PlumaCMS/cli/internal/docs"
	"github.com/PlumaCMS/cli/internal/validate"
)

// docsCommand runs `pluma docs sync <folder>`.
func docsCommand(args []string, out, errOut io.Writer) int {
	if len(args) == 0 || args[0] != "sync" {
		fmt.Fprint(errOut, usage)
		return 2
	}
	var o docs.Options
	flags := flag.NewFlagSet("docs sync", flag.ContinueOnError)
	flags.SetOutput(errOut)
	site := flags.String("site", ".", "site directory")
	asJSON := flags.Bool("json", false, "print the result as JSON")
	flags.StringVar(&o.Collection, "collection", "docs", "docs collection id in site.json")
	flags.BoolVar(&o.Check, "check", false, "report without writing; exit 1 if out of date")
	flags.Func("split", "start an article at each heading of this level, such as '##'", func(v string) error {
		n, err := strconv.Atoi(v)
		if err != nil && v != "" && strings.Trim(v, "#") == "" {
			n, err = len(v), nil
		}
		if err != nil || n < 1 || n > 6 {
			return fmt.Errorf("want '#' to '######', or 1 to 6")
		}
		o.Split = n
		return nil
	})
	from, err := parseOne(flags, args[1:])
	if err != nil {
		return 2
	}
	report, err := docs.Sync(*site, from, o)
	if err != nil {
		return fail(out, errOut, *asJSON, "docs sync", err, 2)
	}
	if *asJSON {
		res := result{Command: "docs sync", OK: true, Site: *site, Notes: report.Notes, Counts: map[string]int{
			"added": len(report.Added), "updated": len(report.Updated), "removed": len(report.Removed), "unchanged": report.Unchanged,
		}}
		for _, group := range []struct {
			what  string
			slugs []string
		}{{"added", report.Added}, {"updated", report.Updated}, {"removed", report.Removed}} {
			for _, slug := range group.slugs {
				res.Changes = append(res.Changes, change{File: slug, What: group.what})
			}
		}
		code := 0
		if o.Check {
			if report.Changed() {
				code = 1
			}
		} else {
			findings, err := validate.Site(*site, time.Now())
			if err != nil {
				return fail(out, errOut, true, "docs sync", err, 2)
			}
			if res.Findings = errorFindings(findings); len(res.Findings) > 0 {
				code = 1
			}
		}
		res.OK = code == 0
		printJSON(out, res)
		return code
	}
	for _, group := range []struct {
		verb, would string
		slugs       []string
	}{{"added", "would add", report.Added}, {"updated", "would update", report.Updated}, {"removed", "would remove", report.Removed}} {
		for _, slug := range group.slugs {
			verb := group.verb
			if o.Check {
				verb = group.would
			}
			fmt.Fprintf(out, "%s %s\n", verb, slug)
		}
	}
	for _, n := range report.Notes {
		fmt.Fprintf(out, "note: %s\n", n)
	}
	fmt.Fprintf(out, "%d added, %d updated, %d removed, %d unchanged\n", len(report.Added), len(report.Updated), len(report.Removed), report.Unchanged)
	if o.Check {
		if report.Changed() {
			return 1
		}
		return 0
	}
	findings, err := validate.Site(*site, time.Now())
	if err != nil {
		fmt.Fprintln(errOut, "pluma:", err)
		return 2
	}
	code := 0
	for _, f := range findings {
		if f.Severity == validate.Error {
			fmt.Fprintf(out, "%-7s %s:%d  [%s] %s\n", f.Severity, f.File, f.Line, f.Rule, f.Message)
			code = 1
		}
	}
	return code
}
