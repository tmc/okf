package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// buildOnce builds the okf binary into a temp dir and returns its path.
func buildOnce(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "okf")
	out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput()
	if err != nil {
		t.Fatalf("build okf: %v\n%s", err, out)
	}
	return bin
}

func run(t *testing.T, bin string, args ...string) (stdout string, exit int) {
	t.Helper()
	cmd := exec.Command(bin, args...)
	var sb strings.Builder
	cmd.Stdout = &sb
	cmd.Stderr = &sb
	err := cmd.Run()
	if err == nil {
		return sb.String(), 0
	}
	if ee, ok := err.(*exec.ExitError); ok {
		return sb.String(), ee.ExitCode()
	}
	t.Fatalf("run %v: %v", args, err)
	return "", -1
}

func TestCLILintConformant(t *testing.T) {
	bin := buildOnce(t)
	bundle := filepath.Join("..", "..", "testdata", "bundles", "crypto_bitcoin")
	out, exit := run(t, bin, "lint", bundle)
	if exit != 0 {
		t.Fatalf("lint exit = %d, want 0\n%s", exit, out)
	}
	if !strings.Contains(out, "0 error(s)") {
		t.Errorf("lint output missing zero-error summary:\n%s", out)
	}
}

func TestCLILintNonConformant(t *testing.T) {
	bin := buildOnce(t)
	dir := t.TempDir()
	// v0.3 §11.1: a block that does not parse as a YAML mapping fails
	// conformance. (A file without type is only a warning; see
	// TestCLILintStrict.)
	mustWrite(t, filepath.Join(dir, "bad.md"), "---\n- not a mapping\n---\nbody\n")
	out, exit := run(t, bin, "lint", dir)
	if exit != 1 {
		t.Fatalf("lint exit = %d, want 1\n%s", exit, out)
	}
	if !strings.Contains(out, "frontmatter-parse") {
		t.Errorf("lint output missing frontmatter-parse error:\n%s", out)
	}
}

func TestCLIView(t *testing.T) {
	bin := buildOnce(t)
	bundle := filepath.Join("..", "..", "testdata", "bundles", "crypto_bitcoin")
	out, exit := run(t, bin, "view", bundle)
	if exit != 0 {
		t.Fatalf("view exit = %d, want 0\n%s", exit, out)
	}
	if !strings.Contains(out, "tables/blocks\t[BigQuery Table]") {
		t.Errorf("view output missing tables/blocks line:\n%s", out)
	}
}

func TestCLIIndex(t *testing.T) {
	bin := buildOnce(t)
	bundle := filepath.Join("..", "..", "testdata", "bundles", "crypto_bitcoin")
	out, exit := run(t, bin, "index", bundle)
	if exit != 0 {
		t.Fatalf("index exit = %d, want 0\n%s", exit, out)
	}
	if !strings.Contains(out, "# Subdirectories") {
		t.Errorf("index output missing Subdirectories:\n%s", out)
	}
}

func TestCLIUnknownCommand(t *testing.T) {
	bin := buildOnce(t)
	_, exit := run(t, bin, "frobnicate")
	if exit != 2 {
		t.Errorf("unknown command exit = %d, want 2", exit)
	}
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCLILintStrict(t *testing.T) {
	bin := buildOnce(t)
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "index.md"), "---\nokf_version: \"0.3\"\n---\n")
	mustWrite(t, filepath.Join(dir, "README.md"), "# Not a concept\n")
	mustWrite(t, filepath.Join(dir, "a.md"), "---\ntype: T\ntitle: A\n---\n")

	// A .md file without frontmatter is skipped with a warning (§3.2).
	out, exit := run(t, bin, "lint", dir)
	if exit != 0 || !strings.Contains(out, "0 error(s), 1 warning(s)") {
		t.Fatalf("lint exit = %d, want 0 with one warning\n%s", exit, out)
	}
	out, exit = run(t, bin, "lint", "-strict", dir)
	if exit != 1 || !strings.Contains(out, "frontmatter-missing") {
		t.Fatalf("lint -strict exit = %d, want 1 with frontmatter-missing\n%s", exit, out)
	}

	// The upstream v0.3 sample bundle is clean even with -strict.
	golden := filepath.Join("..", "..", "testdata", "v0.3", "acme_retail")
	if out, exit := run(t, bin, "lint", "-strict", golden); exit != 0 {
		t.Fatalf("lint -strict acme_retail exit = %d, want 0\n%s", exit, out)
	}
}
