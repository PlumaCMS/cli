package main

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/PlumaCMS/cli/internal/validate"
)

// result is what a command prints with --json, so an app or an agent reads one shape for every
// command: whether it worked, what it wrote, and anything to tell the person. validate keeps its
// own list of findings.
type result struct {
	Command  string             `json:"command"`
	OK       bool               `json:"ok"`
	Site     string             `json:"site,omitempty"`
	Error    string             `json:"error,omitempty"`
	Files    []string           `json:"files,omitempty"`   // written, or for a check, that would be
	Changes  []change           `json:"changes,omitempty"` // what happened to each file
	Counts   map[string]int     `json:"counts,omitempty"`
	Notes    []string           `json:"notes,omitempty"`
	Warnings []string           `json:"warnings,omitempty"`
	Findings []validate.Finding `json:"findings,omitempty"`
}

type change struct {
	File string `json:"file"`
	What string `json:"what"`
	Why  string `json:"why,omitempty"`
}

// printJSON writes a result to out. The exit code is the caller's.
func printJSON(out io.Writer, v any) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		b = []byte(`{"ok":false,"error":"could not write the result"}`)
	}
	fmt.Fprintln(out, string(b))
}

// fail reports an error: as JSON on standard output with --json, so a program reads one stream,
// and otherwise as text on standard error.
func fail(out, errOut io.Writer, asJSON bool, command string, err error, code int) int {
	if asJSON {
		printJSON(out, result{Command: command, Error: err.Error()})
	} else {
		fmt.Fprintln(errOut, "pluma:", err)
	}
	return code
}

// errorFindings are the findings that stop a command.
func errorFindings(all []validate.Finding) []validate.Finding {
	var found []validate.Finding
	for _, f := range all {
		if f.Severity == validate.Error {
			found = append(found, f)
		}
	}
	return found
}
