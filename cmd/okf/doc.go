// Okf is a command-line tool for the Open Knowledge Format (OKF) v0.3.
//
// Usage:
//
//	okf -version               print the OKF specification version and exit
//	okf lint [-strict] [dir]   check a bundle; exit 1 if it is not conformant
//	okf index [dir]            print the generated root index.md (§8)
//	okf view [dir]             list the bundle's concepts by ID, type, and title
//
// Lint prints errors and warnings. Only a §11.1 violation is an error. The
// cases a consumer must accept, such as a .md file without type, an empty
// value, or a broken link, are warnings. With -strict, warnings also make lint
// exit 1, for use in CI. The -strict flag is accepted only by lint.
//
// dir defaults to the current directory. See the okf package for the format.
package main
