package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"sort"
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
	if len(args) == 0 {
		fmt.Fprint(errOut, usage)
		return 2
	}
	e, err := engine.Find(lang)
	if err != nil {
		fmt.Fprintln(errOut, "pluma:", err)
		return 2
	}
	argv, err := e.Command(command, args)
	if err != nil {
		fmt.Fprintln(errOut, "pluma:", err)
		return 2
	}
	if command == "build" {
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
			fmt.Fprintf(errOut, "pluma: the site uses the %s component, which the %s engine does not implement\n", name, e.Lang)
			return 1
		}
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, out, errOut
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
