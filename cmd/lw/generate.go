package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"time"

	"github.com/DevShedLabs/lwcli/internal/generate"
	"github.com/DevShedLabs/lwcli/internal/validate"
)

func generateSitemap(args []string, out, errOut io.Writer) int {
	flags := flag.NewFlagSet("generate sitemap", flag.ContinueOnError)
	flags.SetOutput(errOut)
	site := flags.String("site", ".", "site directory")
	force := flags.Bool("force", false, "replace a sitemap that lw did not write")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() > 0 {
		fmt.Fprint(errOut, usage)
		return 2
	}
	result, findings, err := generate.Sitemap(*site, time.Now(), *force)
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
	fmt.Fprintf(out, "wrote %s with %d URLs under %s\n", result.File, result.Count, result.Base)
	if u, err := url.Parse(result.Base); err == nil && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1") {
		fmt.Fprintln(out, "warning: site.url is a local address; set the public URL before deploying this sitemap")
	}
	return 0
}
