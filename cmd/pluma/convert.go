package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/PlumaCMS/cli/internal/scaffold"
)

var formElement = regexp.MustCompile(`<pluma-form name="[a-z][a-z0-9-]*"></pluma-form>`)

// convertCommand runs `pluma convert --to php|node|static`: it changes how a site is deployed and
// never what it says. The content (site.json, content/, public/assets/) is not touched (DST-5).
func convertCommand(args []string, out, errOut io.Writer) int {
	flags := flag.NewFlagSet("convert", flag.ContinueOnError)
	flags.SetOutput(errOut)
	to := flags.String("to", "", "php, node or static")
	site := flags.String("site", ".", "site directory")
	apply := flags.Bool("apply", false, "make the change; without it, only list it")
	removeEngine := flags.Bool("remove-engine", false, "with --to static: also remove the engine's files, if pluma wrote them")
	output := flags.String("output", "", "with --to static --apply: build the static site here afterwards")
	noInstall := flags.Bool("no-install", false, "with --to php: do not run composer install")
	asJSON := flags.Bool("json", false, "print the result as JSON")
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 || *to == "" {
		fmt.Fprint(errOut, usage)
		return 2
	}
	res := result{Command: "convert", Site: *site}
	code := 0
	var steps []func() int // work for --apply, run after the plan is shown

	switch *to {
	case "php":
		switch {
		case scaffold.HasEngine(*site):
			res.OK = true
			res.Notes = append(res.Notes, "the site is already deployed with the php engine; nothing to change")
		default:
			plan, err := scaffold.PlanEngine(*site, "php")
			if err != nil {
				return fail(out, errOut, *asJSON, "convert", err, 2)
			}
			res.Changes = changes(plan)
			res.OK = true
			steps = append(steps, func() int {
				files, err := scaffold.Engine(*site, "php")
				if err != nil {
					res.OK, res.Error = false, err.Error()
					return 2
				}
				res.Files = files
				if !*noInstall {
					if c := install(*site, errOut, errOut); c != 0 {
						res.OK, res.Error = false, "the files were written, but composer install failed"
						return c
					}
				}
				return 0
			})
		}
	case "static":
		if forms := formsIn(*site); len(forms) > 0 {
			res.Error = "a static site cannot take a form, which needs a server. Files with a form: " + strings.Join(forms, ", ") +
				". Take the form out, or stay on the php engine."
			return finishConvert(out, errOut, *asJSON, &res, 1, nil)
		}
		res.Notes = append(res.Notes, "no feature that needs a server was found")
		res.OK = true
		if *removeEngine {
			plan, err := scaffold.EngineRemoval(*site)
			if err != nil {
				return fail(out, errOut, *asJSON, "convert", err, 2)
			}
			res.Changes = changes(plan)
			steps = append(steps, func() int {
				removed, err := scaffold.RemoveEngine(*site, plan)
				res.Files = removed
				if err != nil {
					res.OK, res.Error = false, err.Error()
					return 2
				}
				res.Notes = append(res.Notes, "vendor/ was left alone; delete it if you no longer need it")
				return 0
			})
		} else if scaffold.HasEngine(*site) {
			res.Notes = append(res.Notes, "the engine's files stay, so the site can still run on php. Add --remove-engine to remove them")
		}
		if *output != "" {
			target := *output
			if !*apply {
				res.Notes = append(res.Notes, "then: pluma build "+*site+" "+target+" --static")
			}
			steps = append(steps, func() int {
				if c := runEngine("", "build", []string{*site, target, "--static"}, errOut, errOut); c != 0 {
					res.OK, res.Error = false, "the files were changed, but the static build failed"
					return c
				}
				res.Notes = append(res.Notes, "built "+target)
				return 0
			})
		} else {
			res.Notes = append(res.Notes, "build it with: pluma build "+*site+" <output> --static")
		}
	case "node":
		return fail(out, errOut, *asJSON, "convert", errors.New("there is no node engine yet; only php and static"), 2)
	default:
		return fail(out, errOut, *asJSON, "convert", fmt.Errorf("--to wants php, node or static, not %q", *to), 2)
	}

	if !*apply {
		res.Notes = append(res.Notes, "nothing was changed: add --apply to make this change")
	} else {
		for _, step := range steps {
			if c := step(); c != 0 {
				code = c
				break
			}
		}
	}
	return finishConvert(out, errOut, *asJSON, &res, code, steps)
}

func changes(plan []scaffold.Change) []change {
	var out []change
	for _, c := range plan {
		out = append(out, change{c.File, c.What, c.Why})
	}
	return out
}

// finishConvert prints the plan or the outcome.
func finishConvert(out, errOut io.Writer, asJSON bool, res *result, code int, _ []func() int) int {
	if asJSON {
		printJSON(out, *res)
		return code
	}
	if res.Error != "" {
		fmt.Fprintln(errOut, "pluma:", res.Error)
	}
	for _, c := range res.Changes {
		line := fmt.Sprintf("%-7s %s", c.What, c.File)
		if c.Why != "" {
			line += "  (" + c.Why + ")"
		}
		fmt.Fprintln(out, line)
	}
	for _, n := range res.Notes {
		fmt.Fprintln(out, n)
	}
	return code
}

// formsIn lists the files under content/ that place a form.
func formsIn(dir string) []string {
	var found []string
	root := filepath.Join(dir, "content")
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !(strings.HasSuffix(path, ".html") || strings.HasSuffix(path, ".md")) {
			return nil
		}
		if raw, err := os.ReadFile(path); err == nil && formElement.Match(raw) {
			rel, _ := filepath.Rel(dir, path)
			found = append(found, filepath.ToSlash(rel))
		}
		return nil
	})
	return found
}
