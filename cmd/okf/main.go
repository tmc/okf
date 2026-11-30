package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/tmc/okf"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	top := flag.NewFlagSet("okf", flag.ContinueOnError)
	top.SetOutput(stderr)
	top.Usage = func() { usage(stderr) }
	showVersion := top.Bool("version", false, "print the OKF specification version and exit")
	if err := top.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *showVersion {
		if top.NArg() > 0 {
			fmt.Fprintf(stderr, "okf: unexpected argument %q with -version\n", top.Arg(0))
			usage(stderr)
			return 2
		}
		fmt.Fprintln(stdout, okf.Version)
		return 0
	}
	if top.NArg() < 1 {
		usage(stderr)
		return 2
	}

	cmd, subArgs := top.Arg(0), top.Args()[1:]
	fs := flag.NewFlagSet("okf "+cmd, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { usage(stderr) }

	var strict *bool
	switch cmd {
	case "lint":
		strict = fs.Bool("strict", false, "fail on warnings too")
	case "index", "view":
	default:
		fmt.Fprintf(stderr, "okf: unknown command %q\n", cmd)
		usage(stderr)
		return 2
	}

	if err := fs.Parse(subArgs); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 1 {
		fmt.Fprintf(stderr, "okf %s: unexpected argument %q\n", cmd, fs.Arg(1))
		usage(stderr)
		return 2
	}
	dir := "."
	if fs.NArg() == 1 {
		dir = fs.Arg(0)
	}

	var err error
	switch cmd {
	case "lint":
		err = runLint(stdout, dir, *strict)
	case "index":
		err = runIndex(stdout, dir)
	case "view":
		err = runView(stdout, dir)
	}
	if err != nil {
		fmt.Fprintf(stderr, "okf %s: %v\n", cmd, err)
		return 1
	}
	return 0
}

func usage(w io.Writer) {
	fmt.Fprint(w, `usage: okf [-version] <command> [flags] [dir]

Commands:
  lint [-strict]  check a bundle against OKF v0.3; exit 1 if it is not
                  conformant (§11.1), or with -strict if there are any warnings
  index           print the generated root index.md for a bundle (§8)
  view            list a bundle's concepts by ID with their type and title

Flags:
  -version        print the OKF specification version and exit

dir defaults to the current directory.
`)
}

// runLint opens the bundle, prints each issue, and returns an error (causing a
// non-zero exit) when the bundle is not conformant, or when strict is set and
// there are warnings.
func runLint(w io.Writer, dir string, strict bool) error {
	b, err := okf.Open(dir)
	if err != nil {
		return err
	}
	issues := okf.Lint(b)
	for _, is := range issues {
		fmt.Fprintln(w, is.String())
	}
	errs, warns := count(issues)
	fmt.Fprintf(w, "\n%d error(s), %d warning(s)\n", errs, warns)
	switch {
	case !okf.Conformant(issues):
		return fmt.Errorf("bundle is not conformant")
	case strict && warns > 0:
		return fmt.Errorf("%d warning(s) with -strict", warns)
	}
	return nil
}

// runIndex prints the generated root index.md body for the bundle.
func runIndex(w io.Writer, dir string) error {
	b, err := okf.Open(dir)
	if err != nil {
		return err
	}
	fmt.Fprint(w, okf.FormatIndex(b, ""))
	return nil
}

// runView lists the bundle's concepts as an agent would see them: by stable ID,
// with type and title, for progressive disclosure (§8).
func runView(w io.Writer, dir string) error {
	b, err := okf.Open(dir)
	if err != nil {
		return err
	}
	for _, id := range b.IDs() {
		c := b.Concepts[id]
		fmt.Fprintf(w, "%s\t[%s]\t%s\n", id, c.Type(), c.DisplayTitle())
	}
	return nil
}

func count(issues []okf.Issue) (errs, warns int) {
	for _, is := range issues {
		switch is.Severity {
		case okf.SeverityError:
			errs++
		case okf.SeverityWarning:
			warns++
		}
	}
	return errs, warns
}
