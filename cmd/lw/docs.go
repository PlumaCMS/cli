package main

import (
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/DevShedLabs/lwcms-cli/internal/docs"
	"github.com/DevShedLabs/lwcms-cli/internal/validate"
)

// docsCommand runs `lw docs sync <folder>`.
func docsCommand(args []string, out, errOut io.Writer) int {
	if len(args) == 0 || args[0] != "sync" {
		fmt.Fprint(errOut, usage)
		return 2
	}
	var o docs.Options
	flags := flag.NewFlagSet("docs sync", flag.ContinueOnError)
	flags.SetOutput(errOut)
	site := flags.String("site", ".", "site directory")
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
		fmt.Fprintln(errOut, "lw:", err)
		return 2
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
		fmt.Fprintln(errOut, "lw:", err)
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
