package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/tmc/okf"
)

var testBin string

func TestMain(m *testing.M) {
	tmpDir, err := os.MkdirTemp("", "okf-cli-test-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "mktemp: %v\n", err)
		os.Exit(1)
	}
	name := "okf"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	testBin = filepath.Join(tmpDir, name)
	out, err := exec.Command("go", "build", "-o", testBin, ".").CombinedOutput()
	if err != nil {
		os.RemoveAll(tmpDir)
		fmt.Fprintf(os.Stderr, "build okf: %v\n%s\n", err, out)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(tmpDir)
	os.Exit(code)
}

func runInProcess(args ...string) (stdout, stderr string, exit int) {
	var outBuf, errBuf bytes.Buffer
	code := run(args, &outBuf, &errBuf)
	return outBuf.String(), errBuf.String(), code
}

func TestRunLintConformant(t *testing.T) {
	bundle := filepath.Join("..", "..", "testdata", "bundles", "crypto_bitcoin")
	out, errOut, exit := runInProcess("lint", bundle)
	if exit != 0 {
		t.Fatalf("lint exit = %d, want 0\nstdout:\n%s\nstderr:\n%s", exit, out, errOut)
	}
	if !strings.Contains(out, "0 error(s)") {
		t.Errorf("lint output missing zero-error summary:\n%s", out)
	}
}

func TestRunLintNonConformant(t *testing.T) {
	dir := t.TempDir()
	// v0.3 §11.1: a block that does not parse as a YAML mapping fails
	// conformance. (A file without type is only a warning; see
	// TestRunLintStrict.)
	mustWrite(t, filepath.Join(dir, "bad.md"), "---\n- not a mapping\n---\nbody\n")
	out, errOut, exit := runInProcess("lint", dir)
	if exit != 1 {
		t.Fatalf("lint exit = %d, want 1\nstdout:\n%s\nstderr:\n%s", exit, out, errOut)
	}
	if !strings.Contains(out, "frontmatter-parse") {
		t.Errorf("lint output missing frontmatter-parse error:\n%s", out)
	}
}

func TestRunLintStrict(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "index.md"), "---\nokf_version: \"0.3\"\n---\n")
	mustWrite(t, filepath.Join(dir, "README.md"), "# Not a concept\n")
	mustWrite(t, filepath.Join(dir, "a.md"), "---\ntype: T\ntitle: A\n---\n")

	// A .md file without frontmatter is skipped with a warning (§3.2).
	out, _, exit := runInProcess("lint", dir)
	if exit != 0 || !strings.Contains(out, "0 error(s), 1 warning(s)") {
		t.Fatalf("lint exit = %d, want 0 with one warning\n%s", exit, out)
	}
	out, errOut, exit := runInProcess("lint", "-strict", dir)
	if exit != 1 || !strings.Contains(out, "frontmatter-missing") {
		t.Fatalf("lint -strict exit = %d, want 1 with frontmatter-missing\nstdout:\n%s\nstderr:\n%s", exit, out, errOut)
	}

	// The upstream v0.3 sample bundle is clean even with -strict.
	golden := filepath.Join("..", "..", "testdata", "v0.3", "acme_retail")
	if out, errOut, exit := runInProcess("lint", "-strict", golden); exit != 0 {
		t.Fatalf("lint -strict acme_retail exit = %d, want 0\nstdout:\n%s\nstderr:\n%s", exit, out, errOut)
	}
}

func TestRunView(t *testing.T) {
	bundle := filepath.Join("..", "..", "testdata", "bundles", "crypto_bitcoin")
	out, errOut, exit := runInProcess("view", bundle)
	if exit != 0 {
		t.Fatalf("view exit = %d, want 0\nstdout:\n%s\nstderr:\n%s", exit, out, errOut)
	}
	if !strings.Contains(out, "tables/blocks\t[BigQuery Table]") {
		t.Errorf("view output missing tables/blocks line:\n%s", out)
	}
}

func TestRunIndex(t *testing.T) {
	bundle := filepath.Join("..", "..", "testdata", "bundles", "crypto_bitcoin")
	out, errOut, exit := runInProcess("index", bundle)
	if exit != 0 {
		t.Fatalf("index exit = %d, want 0\nstdout:\n%s\nstderr:\n%s", exit, out, errOut)
	}
	if !strings.Contains(out, "# Subdirectories") {
		t.Errorf("index output missing Subdirectories:\n%s", out)
	}
}

func TestRunVersion(t *testing.T) {
	out, errOut, exit := runInProcess("-version")
	if exit != 0 {
		t.Fatalf("-version exit = %d, want 0\nstderr:\n%s", exit, errOut)
	}
	if strings.TrimSpace(out) != okf.Version {
		t.Errorf("-version output = %q, want %q", strings.TrimSpace(out), okf.Version)
	}

	_, _, exit = runInProcess("-version", "extra")
	if exit != 2 {
		t.Errorf("-version with extra arg exit = %d, want 2", exit)
	}
}

func TestRunUsageErrors(t *testing.T) {
	bundle := filepath.Join("..", "..", "testdata", "bundles", "crypto_bitcoin")
	cases := []struct {
		name string
		args []string
		want int
	}{
		{"no args", nil, 2},
		{"unknown command", []string{"frobnicate"}, 2},
		{"unknown top flag", []string{"-bogus"}, 2},
		{"view rejects -strict", []string{"view", "-strict", bundle}, 2},
		{"index rejects -strict", []string{"index", "-strict", bundle}, 2},
		{"lint extra positional arg", []string{"lint", bundle, bundle}, 2},
		{"index extra positional arg", []string{"index", bundle, bundle}, 2},
		{"view extra positional arg", []string{"view", bundle, bundle}, 2},
		{"top help", []string{"-h"}, 0},
		{"subcommand help", []string{"lint", "-h"}, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, exit := runInProcess(tc.args...)
			if exit != tc.want {
				t.Errorf("run(%v) exit = %d, want %d", tc.args, exit, tc.want)
			}
		})
	}
}

func TestRunMissingDir(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist")
	for _, cmd := range []string{"lint", "index", "view"} {
		t.Run(cmd, func(t *testing.T) {
			_, errOut, exit := runInProcess(cmd, missing)
			if exit != 1 {
				t.Fatalf("%s missing dir exit = %d, want 1", cmd, exit)
			}
			if !strings.Contains(errOut, "okf "+cmd+":") {
				t.Errorf("%s missing dir stderr = %q, want prefix %q", cmd, errOut, "okf "+cmd+":")
			}
		})
	}
}

func TestBinarySmoke(t *testing.T) {
	cmd := exec.Command(testBin, "-version")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("okf -version: %v\n%s", err, out)
	}
	if strings.TrimSpace(string(out)) != okf.Version {
		t.Errorf("okf -version = %q, want %q", strings.TrimSpace(string(out)), okf.Version)
	}

	bundle := filepath.Join("..", "..", "testdata", "bundles", "crypto_bitcoin")
	cmd = exec.Command(testBin, "lint", bundle)
	out, err = cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("okf lint: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "0 error(s)") {
		t.Errorf("okf lint output missing zero-error summary:\n%s", out)
	}
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
