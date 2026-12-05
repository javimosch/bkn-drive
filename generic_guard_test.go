package main

import (
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
)

// The guard must pass when clean, fail when a term is present, and must not echo
// the term (CI logs are public).
func TestGenericGuardScript(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not available")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	run := func(terms string) (string, error) {
		cmd := exec.Command("bash", "scripts/check-generic.sh")
		cmd.Env = append(os.Environ(), "GENERIC_GUARD_TERMS="+terms)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	// built at runtime: written out literally, the term would match its own test file
	absent := strings.Repeat("q", 12) + "-" + strings.Repeat("x", 12)
	if out, err := run(""); err != nil || !strings.Contains(out, "not set") {
		t.Errorf("without terms the guard must skip cleanly: %v %s", err, out)
	}
	if out, err := run(absent); err != nil || !strings.Contains(out, "clean") {
		t.Errorf("a term that is absent must pass: %v %s", err, out)
	}
	term := "BKN_DRIVE_STATE" // present in the source: the guard must fail on it
	out, err := run(term)
	if err == nil {
		t.Fatalf("a term that is present must fail the guard: %s", out)
	}
	if strings.Contains(out, term) {
		t.Errorf("the guard printed the term it found (CI logs are public): %s", out)
	}
	if !regexpFileLine.MatchString(out) {
		t.Errorf("the guard should report FILE:LINE, got: %s", out)
	}
}

var regexpFileLine = regexp.MustCompile(`(?m)^\s+\S+\.\w+:\d+$`)
