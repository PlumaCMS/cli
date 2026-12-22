// Command pluma is the Pluma CMS command line tool.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/PlumaCMS/cli/internal/migrate"
	"github.com/PlumaCMS/cli/internal/validate"
)

const usage = `Usage:
  pluma engine add <engine directory> | pluma engine list
  pluma [--lang=php] serve <site> [port]
  pluma [--lang=php] link <site> <url>
  pluma [--lang=php] build <site> <output> [--static] [--url <address>]
  pluma create site <directory> --name <name> --description <text> [--url] [--author] [--language] [--timezone] [--engine php] [--no-install]
  pluma create engine php [--site .] [--no-install]
  pluma create page <url path> --title <title> [--site .] [--description] [--nav] [--draft]
  pluma create post <title> [--site .] [--collection blog] [--slug] [--author] [--date] [--draft] [--order n]
                 [--subtitle x] [--summary x]
                 [--category x] [--tag x] [--term taxonomy=x] [--new-terms]
  pluma create collection <id> [--site .] [--layout blog|docs] [--title] [--description] [--path]
                 [--taxonomy id[=Title]] [--group-by id] [--listing list|topics] [--nav]
  pluma create term <label> [--site .] [--taxonomy category] [--slug] [--description]
  pluma docs sync <markdown folder> [--site .] [--collection docs] [--split '##'] [--check]
  pluma theme update [--site .] [--check] [--force]
  pluma generate sitemap|robots [--site .] [--force]
  pluma validate [--json] [directory]
  pluma info [--json] [directory]
  pluma convert --to php|node|static [--site .] [--apply] [--remove-engine] [--output <dir>] [--no-install] [--json]
  pluma migrate <old site> -o <new site> [--name] [--description] [--url] [--language] [--timezone] [--engine php]
  pluma migrate blog --from <blog directory> --to <site directory> [--collection blog] [--dry-run]

create makes a new site, page, collection, article or taxonomy term.
docs sync builds a docs collection from Markdown, replacing only what it generated.
theme update brings the base theme up to date; edited files are skipped, custom.css is never read.
generate writes public/sitemap.xml or public/robots.txt from a valid site.
serve, link and build are run by a registered engine; --lang picks one if there are several.
build --static writes plain files for a static host, and refuses a site that needs a server.
--url sets the public address for that build alone, so a production build needs no edit to site.json.
validate checks a site against the Pluma CMS specification.
convert changes how a site is deployed, never its content. It only lists the change unless you add --apply.
info lists a site's pages, articles and settings; it only reads.
--json prints one result as JSON on standard output, for an app or an agent. It works with create, docs sync,
theme update, generate, build and info; validate prints its findings as a list.
migrate creates a new site from an old PHP site, which is not changed.
migrate blog converts a Blogger blog into a site's collection. The source is not changed.
Exit status: 0 passed, 1 validation failed, 2 could not run.
`

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, out, errOut io.Writer) int {
	lang, args := takeLang(args)
	if len(args) >= 1 {
		switch args[0] {
		case "serve", "link", "build":
			return runEngine(lang, args[0], args[1:], out, errOut)
		}
	}
	if lang != "" {
		fmt.Fprintln(errOut, "pluma: --lang applies only to serve, link and build")
		return 2
	}
	if len(args) >= 1 && args[0] == "convert" {
		return convertCommand(args[1:], out, errOut)
	}
	if len(args) >= 1 && args[0] == "info" {
		return infoCommand(args[1:], out, errOut)
	}
	if len(args) >= 1 && args[0] == "docs" {
		return docsCommand(args[1:], out, errOut)
	}
	if len(args) >= 1 && args[0] == "theme" {
		return themeCommand(args[1:], out, errOut)
	}
	if len(args) >= 1 && args[0] == "engine" {
		return manageEngines(args[1:], out, errOut)
	}
	if len(args) >= 1 && args[0] == "create" {
		return create(args[1:], out, errOut)
	}
	if len(args) >= 2 && args[0] == "generate" {
		return generateFile(args[1], args[2:], out, errOut)
	}
	if len(args) >= 2 && args[0] == "migrate" && args[1] == "blog" {
		return migrateBlog(args[2:], out, errOut)
	}
	if len(args) >= 1 && args[0] == "migrate" {
		return migrateSite(args[1:], out, errOut)
	}
	if len(args) == 0 || args[0] != "validate" {
		fmt.Fprint(errOut, usage)
		return 2
	}
	flags := flag.NewFlagSet("validate", flag.ContinueOnError)
	flags.SetOutput(errOut)
	asJSON := flags.Bool("json", false, "print findings as JSON")
	if err := flags.Parse(args[1:]); err != nil {
		return 2
	}
	if flags.NArg() > 1 {
		fmt.Fprint(errOut, usage)
		return 2
	}
	dir := "."
	if flags.NArg() == 1 {
		dir = flags.Arg(0)
	}
	findings, err := validate.Site(dir, time.Now())
	if err != nil {
		fmt.Fprintln(errOut, "pluma:", err)
		return 2
	}
	failed, warned := 0, 0
	for _, f := range findings {
		if f.Severity == validate.Error {
			failed++
		} else {
			warned++
		}
	}
	if *asJSON {
		b, err := validate.MarshalFindings(findings)
		if err != nil {
			fmt.Fprintln(errOut, "pluma:", err)
			return 2
		}
		fmt.Fprintln(out, string(b))
	} else {
		for _, f := range findings {
			at := f.File
			if f.Line > 0 {
				at = fmt.Sprintf("%s:%d", at, f.Line)
			}
			fmt.Fprintf(out, "%-7s %s  [%s] %s\n", f.Severity, at, f.Rule, f.Message)
		}
		verdict := "PASS"
		if failed > 0 {
			verdict = "FAIL"
		}
		fmt.Fprintf(out, "%s: %d errors, %d warnings\n", verdict, failed, warned)
	}
	if failed > 0 {
		return 1
	}
	return 0
}

func migrateBlog(args []string, out, errOut io.Writer) int {
	flags := flag.NewFlagSet("migrate blog", flag.ContinueOnError)
	flags.SetOutput(errOut)
	from := flags.String("from", "", "Blogger blog directory, the one holding articles/")
	to := flags.String("to", "", "Pluma CMS site directory, holding site.json")
	collection := flags.String("collection", "blog", "collection id in site.json")
	dryRun := flags.Bool("dry-run", false, "report without writing")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if *from == "" || *to == "" || flags.NArg() > 0 {
		fmt.Fprint(errOut, usage)
		return 2
	}
	report, err := migrate.Blog(*from, *to, *collection, *dryRun)
	if err != nil {
		fmt.Fprintln(errOut, "pluma:", err)
		return 2
	}
	verb := "wrote"
	if *dryRun {
		verb = "would write"
	}
	for _, f := range report.Written {
		fmt.Fprintf(out, "%s %s\n", verb, f)
	}
	for _, n := range report.Notes {
		fmt.Fprintf(out, "note: %s\n", n)
	}
	return 0
}

// takeLang removes a leading --lang flag.
func takeLang(args []string) (string, []string) {
	if len(args) > 0 {
		if v, ok := strings.CutPrefix(args[0], "--lang="); ok {
			return v, args[1:]
		}
		if args[0] == "--lang" && len(args) > 1 {
			return args[1], args[2:]
		}
	}
	return "", args
}
