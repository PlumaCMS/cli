package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/PlumaCMS/cli/internal/engine"
	"github.com/PlumaCMS/cli/internal/validate"
)

func manageEngines(args []string, out, errOut io.Writer) int {
	switch {
	case len(args) == 2 && args[0] == "add":
		e, err := engine.Add(args[1])
		if err != nil {
			fmt.Fprintln(errOut, "pluma:", err)
			return 2
		}
		fmt.Fprintf(out, "registered the %s engine at %s\n", e.Lang, e.Dir)
	case len(args) == 1 && args[0] == "list":
		list, err := engine.List()
		if err != nil {
			fmt.Fprintln(errOut, "pluma:", err)
			return 2
		}
		var langs []string
		for l := range list {
			langs = append(langs, l)
		}
		sort.Strings(langs)
		for _, l := range langs {
			fmt.Fprintf(out, "%s\t%s\n", l, list[l])
		}
	default:
		fmt.Fprint(errOut, usage)
		return 2
	}
	return 0
}

// runEngine hands serve, link or build to the registered engine.
func runEngine(lang, command string, args []string, out, errOut io.Writer) int {
	// --json belongs to pluma, not to the engine, so it is taken out before the rest goes on.
	asJSON := slices.Contains(args, "--json")
	args = slices.DeleteFunc(slices.Clone(args), func(a string) bool { return a == "--json" })
	if len(args) == 0 {
		fmt.Fprint(errOut, usage)
		return 2
	}
	if asJSON && command != "build" {
		return fail(out, errOut, true, command, fmt.Errorf("--json applies to build; %s keeps running and prints as it goes", command), 2)
	}
	e, err := engine.Find(lang)
	if err != nil {
		return fail(out, errOut, asJSON, command, err, 2)
	}
	argv, err := e.Command(command, args)
	if err != nil {
		return fail(out, errOut, asJSON, command, err, 2)
	}
	if command == "build" && asJSON {
		findings, err := validate.Site(args[0], time.Now())
		if err != nil {
			return fail(out, errOut, true, "build", err, 2)
		}
		if failed := errorFindings(findings); len(failed) > 0 {
			printJSON(out, result{Command: "build", Site: args[0], Error: "not built: the site does not pass validation", Findings: failed})
			return 1
		}
	} else if command == "build" {
		if code := run([]string{"validate", args[0]}, out, errOut); code != 0 {
			fmt.Fprintln(errOut, "pluma: not built")
			return code
		}
	} else if _, err := validate.Site(args[0], time.Now()); err != nil {
		fmt.Fprintln(errOut, "pluma:", err)
		return 2
	}
	for _, name := range validate.Components(args[0]) {
		if !slices.Contains(e.Components, name) {
			return fail(out, errOut, asJSON, command, fmt.Errorf("the site uses the %s component, which the %s engine does not implement", name, e.Lang), 1)
		}
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, out, errOut
	var said, complained bytes.Buffer
	if asJSON {
		cmd.Stdout, cmd.Stderr = &said, &complained
	}
	// Pass interrupts on, so stopping pluma also stops a running preview server.
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)
	if err := cmd.Start(); err != nil {
		fmt.Fprintln(errOut, "pluma:", err)
		return 2
	}
	done := make(chan struct{})
	defer close(done)
	go func() {
		for {
			select {
			case s := <-signals:
				_ = cmd.Process.Signal(s)
			case <-done:
				return
			}
		}
	}()
	err = cmd.Wait()
	if asJSON {
		return buildResult(out, args, &said, &complained, err)
	}
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit) && exit.ExitCode() >= 0:
		return exit.ExitCode()
	case err != nil:
		fmt.Fprintln(errOut, "pluma:", err)
		return 2
	}
	return 0
}

// buildResult turns what an engine printed into one result. A line that begins with "warning:" is a
// warning, and the other lines are notes; the engine's own error text is the error.
func buildResult(out io.Writer, args []string, said, complained *bytes.Buffer, runErr error) int {
	res := result{Command: "build", Site: args[0], OK: runErr == nil}
	for _, line := range strings.Split(strings.TrimSpace(said.String()), "\n") {
		switch {
		case line == "":
		case strings.HasPrefix(line, "warning:"):
			res.Warnings = append(res.Warnings, strings.TrimSpace(strings.TrimPrefix(line, "warning:")))
		default:
			res.Notes = append(res.Notes, line)
		}
	}
	code := 0
	if runErr != nil {
		res.Error = strings.TrimSpace(complained.String())
		if res.Error == "" {
			res.Error = runErr.Error()
		}
		code = 2
		var exit *exec.ExitError
		if errors.As(runErr, &exit) && exit.ExitCode() > 0 {
			code = exit.ExitCode()
		}
	}
	printJSON(out, res)
	return code
}
