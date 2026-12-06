package main

import (
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/DevShedLabs/lwcms-cli/internal/migrate"
	"github.com/DevShedLabs/lwcms-cli/internal/validate"
)

// migrateSite creates a new site from an old one, then reports what is left to do.
func migrateSite(args []string, out, errOut io.Writer) int {
	flags := flag.NewFlagSet("migrate", flag.ContinueOnError)
	flags.SetOutput(errOut)
	var o migrate.SiteOptions
	var output string
	flags.StringVar(&output, "o", "", "directory for the new site; must be missing or empty")
	flags.StringVar(&output, "output", "", "same as -o")
	flags.StringVar(&o.Name, "name", "", "site name (default: the old folder name)")
	flags.StringVar(&o.Description, "description", "", "site description (default: from the home page)")
	flags.StringVar(&o.URL, "url", "", "public URL (default: from the old sitemap)")
	flags.StringVar(&o.Language, "language", "", "language tag (default en-US)")
	flags.StringVar(&o.Timezone, "timezone", localZone(), "IANA time zone")
	flags.StringVar(&o.Engine, "engine", "", "engine to deploy with, such as php: adds composer.json and an entry point")
	from, err := parseOne(flags, args)
	if err != nil || output == "" {
		fmt.Fprint(errOut, usage)
		return 2
	}
	report, err := migrate.Site(from, output, o)
	if err != nil {
		fmt.Fprintln(errOut, "lw:", err)
		return 2
	}
	fmt.Fprintf(out, "created %s: %d files. %s was not changed.\n", output, len(report.Written), from)
	for _, n := range report.Notes {
		fmt.Fprintln(out, "  review:", n)
	}
	findings, err := validate.Site(output, time.Now())
	if err != nil {
		fmt.Fprintln(errOut, "lw:", err)
		return 2
	}
	failed := 0
	for _, f := range findings {
		if f.Severity == validate.Error {
			failed++
		}
	}
	fmt.Fprintf(out, "%d review notes. Validation: %d errors, %d warnings (lw validate %s)\n",
		len(report.Notes), failed, len(findings)-failed, output)
	return 0
}
