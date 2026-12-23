package main

import (
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/PlumaCMS/cli/internal/info"
)

// infoCommand runs `pluma info`: what a site holds, for an app or an agent to show.
func infoCommand(args []string, out, errOut io.Writer) int {
	flags := flag.NewFlagSet("info", flag.ContinueOnError)
	flags.SetOutput(errOut)
	asJSON := flags.Bool("json", false, "print the site as JSON")
	dir, err := parseOptionalOne(flags, args)
	if err != nil {
		return 2
	}
	site, err := info.Read(dir, time.Now())
	if err != nil {
		return fail(out, errOut, *asJSON, "info", err, 2)
	}
	if *asJSON {
		printJSON(out, site)
		return 0
	}
	fmt.Fprintf(out, "%s: %s\n", site.Name, site.Description)
	if site.URL != "" {
		fmt.Fprintf(out, "url %s\n", site.URL)
	} else {
		fmt.Fprintln(out, "url not set (PLUMA_SITE_URL in .env)")
	}
	fmt.Fprintf(out, "%s, %s, today %s\n", site.Language, site.Timezone, site.Today)
	fmt.Fprintf(out, "\npages (%d)\n", len(site.Pages))
	for _, p := range site.Pages {
		fmt.Fprintf(out, "  %-10s %s  %s\n", p.Status, p.URL, p.Title)
	}
	for _, c := range site.Collections {
		fmt.Fprintf(out, "\n%s %s (%s): %d published, %d scheduled, %d draft\n", c.ID, c.Path, c.Layout, c.Counts.Published, c.Counts.Scheduled, c.Counts.Draft)
		for _, a := range c.Articles {
			fmt.Fprintf(out, "  %-10s %s  %s\n", a.Status, a.URL, a.Title)
		}
	}
	return 0
}

// parseOptionalOne parses flags and at most one directory, which defaults to the current one.
func parseOptionalOne(flags *flag.FlagSet, args []string) (string, error) {
	var dirs []string
	for {
		if err := flags.Parse(args); err != nil {
			return "", err
		}
		if flags.NArg() == 0 {
			break
		}
		dirs = append(dirs, flags.Arg(0))
		args = flags.Args()[1:]
	}
	switch len(dirs) {
	case 0:
		return ".", nil
	case 1:
		return dirs[0], nil
	}
	err := fmt.Errorf("%s takes at most one directory", flags.Name())
	fmt.Fprintln(flags.Output(), "pluma:", err)
	return "", err
}
