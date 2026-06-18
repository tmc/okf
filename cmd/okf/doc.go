// Okf is a command-line tool for the Open Knowledge Format (OKF) v0.1.
//
// Usage:
//
//	okf lint [dir]    check a bundle for §9 conformance; non-zero exit on failure
//	okf index [dir]   print the generated index.md for the bundle root (§6)
//	okf view [dir]    list the bundle's concepts by ID with their type and title
//
// dir defaults to the current directory. See the okf package for the format.
package main
