package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
)

// composer installs a site's packages. Tests replace it, so they need no network.
var composer = func(dir string, out, errOut io.Writer) error {
	path, err := exec.LookPath("composer")
	if err != nil {
		return fmt.Errorf("composer is not installed")
	}
	cmd := exec.Command(path, "install", "--no-interaction")
	cmd.Dir, cmd.Stdout, cmd.Stderr = dir, out, errOut
	return cmd.Run()
}

// install runs composer if the site has a manifest. The files are already written, so a
// failure only means the packages still have to be fetched.
func install(dir string, out, errOut io.Writer) int {
	if _, err := os.Stat(filepath.Join(dir, "composer.json")); err != nil {
		return 0
	}
	fmt.Fprintln(out, "running composer install")
	if err := composer(dir, out, errOut); err != nil {
		fmt.Fprintf(errOut, "pluma: composer install failed (%v); the site will not run until it succeeds in %s\n", err, dir)
		return 1
	}
	fmt.Fprintln(out, "commit composer.json and composer.lock, never vendor/")
	return 0
}
