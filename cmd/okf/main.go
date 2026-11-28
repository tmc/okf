package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/tmc/okf"
)

func main() {
	flag.Usage = usage
	flag.Parse()
	if flag.NArg() < 1 {
		usage()
		os.Exit(2)
	}

	cmd, args := flag.Arg(0), flag.Args()[1:]
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	fs.Usage = usage
	strict := fs.Bool("strict", false, "with lint: fail on warnings too")
	fs.Parse(args)
	dir := "."
	if fs.NArg() > 0 {
		dir = fs.Arg(0)
	}

	var err error
	switch cmd {
	case "lint":
		err = runLint(dir, *strict)
	case "index":
		err = runIndex(dir)
	case "view":
		err = runView(dir)
	default:
		fmt.Fprintf(os.Stderr, "okf: unknown command %q\n", cmd)
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "okf %s: %v\n", cmd, err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `usage: okf <command> [-strict] [dir]

Commands:
  lint     check a bundle against OKF v0.3; exit 1 if it is not conformant
           (§11.1), or with -strict if there are any warnings
  index    print the generated root index.md for a bundle (§8)
  view     list a bundle's concepts by ID with their type and title

dir defaults to the current directory.
`)
}

// runLint opens the bundle, prints each issue, and returns an error (causing a
// non-zero exit) when the bundle is not conformant, or when strict is set and
// there are warnings.
func runLint(dir string, strict bool) error {
	b, err := okf.Open(dir)
	if err != nil {
		return err
	}
	issues := okf.Lint(b)
	for _, is := range issues {
		fmt.Println(is.String())
	}
	errs, warns := count(issues)
	fmt.Printf("\n%d error(s), %d warning(s)\n", errs, warns)
	switch {
	case !okf.Conformant(issues):
		return fmt.Errorf("bundle is not conformant")
	case strict && warns > 0:
		return fmt.Errorf("%d warning(s) with -strict", warns)
	}
	return nil
}

// runIndex prints the generated root index.md body for the bundle.
func runIndex(dir string) error {
	b, err := okf.Open(dir)
	if err != nil {
		return err
	}
	fmt.Print(okf.FormatIndex(b, ""))
	return nil
}

// runView lists the bundle's concepts as an agent would see them: by stable ID,
// with type and title, for progressive disclosure (§8).
func runView(dir string) error {
	b, err := okf.Open(dir)
	if err != nil {
		return err
	}
	for _, id := range b.IDs() {
		c := b.Concepts[id]
		fmt.Printf("%s\t[%s]\t%s\n", id, c.Type(), c.DisplayTitle())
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
