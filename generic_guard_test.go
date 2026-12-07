package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var fileLine = regexp.MustCompile(`(?m)^\s+\S+\.\w+:\d+$`)

// guardEnv: terms (if any) in the environment, and a terms FILE that never exists, so a
// developer's own ~/.config file cannot change what a test sees.
func guardEnv(dir, terms string) []string {
	return append(os.Environ(), "GENERIC_GUARD_TERMS="+terms, "GENERIC_GUARD_TERMS_FILE="+filepath.Join(dir, "no-such-file"))
}

func needTools(t *testing.T) {
	t.Helper()
	for _, tool := range []string{"bash", "git"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " not available")
		}
	}
}

func TestGenericGuardScript(t *testing.T) {
	needTools(t)
	run := func(terms string, args ...string) (string, error) {
		cmd := exec.Command("bash", append([]string{"scripts/check-generic.sh"}, args...)...)
		cmd.Env = guardEnv(t.TempDir(), terms)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	// built at runtime: written out literally, the term would match its own test file
	absent := strings.Repeat("q", 12) + "-" + strings.Repeat("x", 12)
	if out, err := run(""); err != nil || !strings.Contains(out, "no terms configured") {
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
	if !fileLine.MatchString(out) {
		t.Errorf("the guard should report FILE:LINE, got: %s", out)
	}
}

// The modes the git hooks use, in a throwaway repository.
func TestGenericGuardModes(t *testing.T) {
	needTools(t)
	script, err := os.ReadFile("scripts/check-generic.sh")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.test", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.test")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	write := func(name, body string) {
		t.Helper()
		p := filepath.Join(dir, name)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	guard := func(terms string, args ...string) (string, int) {
		cmd := exec.Command("bash", append([]string{"scripts/check-generic.sh"}, args...)...)
		cmd.Dir = dir
		cmd.Env = guardEnv(dir, terms)
		out, err := cmd.CombinedOutput()
		code := 0
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		}
		return string(out), code
	}

	term := "zq" + "xj" + "-acme" // runtime-built
	git("init", "-q")
	write("scripts/check-generic.sh", string(script))
	write("clean.txt", "nothing to see\n")
	git("add", "-A")
	git("commit", "-q", "-m", "first, clean")

	// staged vs unstaged: --staged looks at the index only
	write("leak.txt", "the "+term+" association\n")
	if out, code := guard(term, "--staged"); code != 0 {
		t.Errorf("an unstaged leak must not fail --staged: %d %s", code, out)
	}
	git("add", "leak.txt")
	out, code := guard(term, "--staged")
	if code != 1 || !strings.Contains(out, "leak.txt:1") || strings.Contains(out, term) {
		t.Errorf("a staged leak must fail with FILE:LINE and without the term: %d %s", code, out)
	}
	// the tree mode sees it once tracked
	if _, code := guard(term); code != 1 {
		t.Errorf("tree mode must fail on a tracked leak: %d", code)
	}

	// commit messages
	write("msg-bad", "fix for the "+term+" deployment\n")
	write("msg-ok", "a neutral message\n")
	if out, code := guard(term, "--message", filepath.Join(dir, "msg-bad")); code != 1 || strings.Contains(out, term) {
		t.Errorf("a bad message must fail without echoing it: %d %s", code, out)
	}
	if _, code := guard(term, "--message", filepath.Join(dir, "msg-ok")); code != 0 {
		t.Errorf("a clean message must pass: %d", code)
	}
	git("rm", "-q", "-f", "leak.txt")
	git("commit", "-q", "--allow-empty", "-m", "mentions "+term)
	git("commit", "-q", "--allow-empty", "-m", "clean follow-up")
	if out, code := guard(term, "--range", "HEAD~2..HEAD"); code != 1 || strings.Contains(out, term) {
		t.Errorf("a range containing a bad message must fail: %d %s", code, out)
	}
	if _, code := guard(term, "--range", "HEAD~1..HEAD"); code != 0 {
		t.Errorf("a range without a bad message must pass: %d", code)
	}

	// the terms can come from a file outside the repository (comments and blanks ignored)
	f := filepath.Join(t.TempDir(), "terms")
	_ = os.WriteFile(f, []byte("# names to keep out\n\n"+term+"\n"), 0o600)
	cmd := exec.Command("bash", "scripts/check-generic.sh", "--message", filepath.Join(dir, "msg-bad"))
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GENERIC_GUARD_TERMS=", "GENERIC_GUARD_TERMS_FILE="+f)
	if err := cmd.Run(); err == nil {
		t.Error("terms read from a file must be enforced")
	}
}
