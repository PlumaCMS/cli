package main

import (
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/DevShedLabs/lwcms-cli/internal/theme"
)

// themeCommand runs `lw theme update`.
func themeCommand(args []string, out, errOut io.Writer) int {
	if len(args) == 0 || args[0] != "update" {
		fmt.Fprint(errOut, usage)
		return 2
	}
	flags := flag.NewFlagSet("theme update", flag.ContinueOnError)
	flags.SetOutput(errOut)
	site := flags.String("site", ".", "site directory")
	o := theme.Options{Now: time.Now()}
	flags.BoolVar(&o.Check, "check", false, "report what would change, and change nothing")
	flags.BoolVar(&o.Force, "force", false, "also replace edited base files, keeping a copy in .lw-backup")
	if err := flags.Parse(args[1:]); err != nil || flags.NArg() > 0 {
		return 2
	}
	changes, err := theme.Update(*site, o)
	if err != nil {
		fmt.Fprintln(errOut, "lw:", err)
		return 2
	}
	for _, c := range changes {
		fmt.Fprintf(out, "%s: %s\n", c.File, c.What)
	}
	switch {
	case len(changes) == 0:
		fmt.Fprintln(out, "The theme is up to date.")
	case o.Check:
		fmt.Fprintln(out, "Nothing was changed.")
	}
	return 0
}
