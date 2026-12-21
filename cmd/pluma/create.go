package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/PlumaCMS/cli/internal/scaffold"
	"github.com/PlumaCMS/cli/internal/validate"
)

// parseOne parses flags that may come before or after a single argument.
func parseOne(flags *flag.FlagSet, args []string) (string, error) {
	var found []string
	for {
		if err := flags.Parse(args); err != nil {
			return "", err
		}
		if flags.NArg() == 0 {
			break
		}
		found = append(found, flags.Arg(0))
		args = flags.Args()[1:]
	}
	if len(found) != 1 {
		err := fmt.Errorf("%s needs exactly one argument, got %d", flags.Name(), len(found))
		fmt.Fprintln(flags.Output(), "pluma:", err)
		return "", err
	}
	return found[0], nil
}

// localZone guesses this machine's IANA zone for a new site, falling back to UTC.
func localZone() string {
	name := os.Getenv("TZ")
	if name == "" {
		if target, err := os.Readlink("/etc/localtime"); err == nil {
			_, name, _ = strings.Cut(target, "zoneinfo/")
		}
	}
	if _, err := validate.Location(name); err != nil || name == "" {
		return "UTC"
	}
	return name
}

func create(args []string, out, errOut io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(errOut, usage)
		return 2
	}
	flags := flag.NewFlagSet("create "+args[0], flag.ContinueOnError)
	flags.SetOutput(errOut)
	asJSON := flags.Bool("json", false, "print the result as JSON")
	var run func(arg string) ([]string, string, error)
	// For commands that add an engine: the directory to install in, after writing.
	var packages string
	var noInstall *bool

	switch args[0] {
	case "site":
		var o scaffold.SiteOptions
		flags.StringVar(&o.Name, "name", "", "site name (required)")
		flags.StringVar(&o.Description, "description", "", "one sentence about the site (required)")
		flags.StringVar(&o.URL, "url", "", "public URL (default http://localhost:8000/)")
		flags.StringVar(&o.Language, "language", "", "language tag (default en-US)")
		flags.StringVar(&o.Author, "author", "", "author name")
		flags.StringVar(&o.Timezone, "timezone", localZone(), "IANA time zone for publishing dates")
		flags.StringVar(&o.Engine, "engine", "", "engine to deploy with, such as php: adds composer.json and an entry point")
		noInstall = flags.Bool("no-install", false, "with --engine: do not run composer install")
		run = func(dir string) ([]string, string, error) {
			files, err := scaffold.Site(dir, o)
			if o.Engine != "" {
				packages = dir
			}
			return files, dir, err
		}
	case "engine":
		site := flags.String("site", ".", "site directory")
		noInstall = flags.Bool("no-install", false, "do not run composer install")
		run = func(lang string) ([]string, string, error) {
			files, err := scaffold.Engine(*site, lang)
			packages = *site
			return files, *site, err
		}
	case "page":
		var o scaffold.PageOptions
		site := flags.String("site", ".", "site directory")
		flags.StringVar(&o.Title, "title", "", "page title (required)")
		flags.StringVar(&o.Description, "description", "", "page description")
		flags.BoolVar(&o.Nav, "nav", false, "add to the main navigation")
		flags.BoolVar(&o.Draft, "draft", false, "keep the page private")
		run = func(url string) ([]string, string, error) {
			o.URL = url
			files, err := scaffold.Page(*site, o)
			return files, *site, err
		}
	case "post":
		var o scaffold.PostOptions
		site := flags.String("site", ".", "site directory")
		flags.StringVar(&o.Slug, "slug", "", "URL slug (default from the title)")
		flags.StringVar(&o.Collection, "collection", "blog", "collection id in site.json")
		flags.StringVar(&o.Author, "author", "", "author name (default the site's)")
		flags.StringVar(&o.Subtitle, "subtitle", "", "a line under the title")
		flags.StringVar(&o.Summary, "summary", "", "the excerpt on the index, and the description for search engines")
		flags.BoolVar(&o.Draft, "draft", false, "keep the post private")
		flags.Func("order", "position in a docs collection (default: last)", func(v string) error {
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 {
				return fmt.Errorf("order must be a whole number, 0 or more")
			}
			o.Order = &n
			return nil
		})
		date := flags.String("date", "", "publication date, YYYY-MM-DD (default today)")
		term := func(taxonomy string) func(string) error {
			return func(v string) error {
				name, value := taxonomy, v
				if name == "" {
					var ok bool
					if name, value, ok = strings.Cut(v, "="); !ok {
						return fmt.Errorf("want taxonomy=term")
					}
				}
				o.Terms = append(o.Terms, scaffold.Term{Taxonomy: name, Value: value})
				return nil
			}
		}
		flags.Func("category", "category, may be repeated", term("category"))
		flags.Func("tag", "tag, may be repeated", term("tag"))
		flags.Func("term", "taxonomy=term, may be repeated", term(""))
		flags.BoolVar(&o.NewTerms, "new-terms", false, "declare terms that site.json does not have yet")
		run = func(title string) ([]string, string, error) {
			o.Title = title
			if *date != "" {
				var err error
				if o.Date, err = time.Parse("2006-01-02", *date); err != nil {
					return nil, *site, fmt.Errorf("date %q is not YYYY-MM-DD", *date)
				}
			}
			files, err := scaffold.Post(*site, o)
			return files, *site, err
		}
	case "collection":
		var o scaffold.CollectionOptions
		site := flags.String("site", ".", "site directory")
		flags.StringVar(&o.Title, "title", "", "title (default from the id)")
		flags.StringVar(&o.Description, "description", "", "one sentence about the collection")
		flags.StringVar(&o.Path, "path", "", "URL path (default /<id>/)")
		flags.StringVar(&o.Layout, "layout", "blog", "blog or docs")
		flags.StringVar(&o.GroupBy, "group-by", "", "docs only: taxonomy that groups the navigation")
		flags.StringVar(&o.Listing, "listing", "", "docs only: list (default) or topics")
		flags.BoolVar(&o.Nav, "nav", false, "add to the main navigation")
		flags.Func("taxonomy", "id or id=Title, may be repeated", func(v string) error {
			o.Taxonomies = append(o.Taxonomies, v)
			return nil
		})
		run = func(id string) ([]string, string, error) {
			o.ID = id
			files, err := scaffold.Collection(*site, o)
			return files, *site, err
		}
	case "term":
		var o scaffold.TermOptions
		site := flags.String("site", ".", "site directory")
		flags.StringVar(&o.Taxonomy, "taxonomy", "category", "taxonomy id in site.json")
		flags.StringVar(&o.Slug, "slug", "", "URL slug (default from the label)")
		flags.StringVar(&o.Description, "description", "", "shown on the term's page")
		run = func(label string) ([]string, string, error) {
			o.Label = label
			files, err := scaffold.NewTerm(*site, o)
			return files, *site, err
		}
	default:
		fmt.Fprint(errOut, usage)
		return 2
	}

	arg, err := parseOne(flags, args[1:])
	if err != nil {
		return 2
	}
	files, dir, err := run(arg)
	if err != nil {
		return fail(out, errOut, *asJSON, "create "+args[0], err, 2)
	}
	if *asJSON {
		res := result{Command: "create " + args[0], OK: true, Site: dir, Files: files}
		code := 0
		if packages != "" && !*noInstall {
			// Composer's own progress goes to standard error, so standard output stays one result.
			if code = install(packages, errOut, errOut); code != 0 {
				res.OK = false
				res.Error = "the files were written, but composer install failed"
			}
		} else if args[0] == "site" && packages == "" {
			res.Notes = []string{"no engine added: to deploy with Composer, run `pluma create engine php --site " + dir + "`"}
		}
		printJSON(out, res)
		return code
	}
	fmt.Fprintf(out, "in %s:\n", dir)
	for _, f := range files {
		fmt.Fprintf(out, "  %s\n", f)
	}
	if packages != "" && !*noInstall {
		return install(packages, out, errOut)
	}
	if args[0] == "site" && packages == "" {
		fmt.Fprintf(out, "no engine added: to deploy with Composer, run `pluma create engine php --site %s`\n", dir)
	}
	return 0
}
