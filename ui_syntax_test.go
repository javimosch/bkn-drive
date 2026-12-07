package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/evanw/esbuild/pkg/api"
)

// The UI is JSX compiled in the browser, so a syntax error only shows up as a
// blank page for whoever opens it. Parsing every file here (esbuild as a library,
// test-only: it is not linked into the shipped binary) turns that into a failing
// test, without node.
func parseJSX(src string) []api.Message {
	return api.Transform(src, api.TransformOptions{Loader: api.LoaderJSX, LogLevel: api.LogLevelSilent}).Errors
}

func TestUISourcesParse(t *testing.T) {
	var files []string
	_ = filepath.WalkDir("ui/js", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && (strings.HasSuffix(p, ".js") || strings.HasSuffix(p, ".jsx")) {
			files = append(files, p)
		}
		return nil
	})
	if len(files) < 8 {
		t.Fatalf("expected the UI sources under ui/js, found %d files", len(files))
	}
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range parseJSX(string(src)) {
			line := 0
			if e.Location != nil {
				line = e.Location.Line
			}
			t.Errorf("%s:%d: %s", f, line, e.Text)
		}
	}
}

// A check that cannot fail proves nothing: broken JSX must be reported.
func TestUISyntaxCheckCatchesBrokenJSX(t *testing.T) {
	if len(parseJSX("function X() { return (<div>\n}\n")) == 0 {
		t.Fatal("the parser accepted an unclosed element: the syntax check is not checking anything")
	}
	if len(parseJSX("function X() { return <div>ok</div>; }")) != 0 {
		t.Fatal("the parser rejected valid JSX")
	}
}

// A view whose script tag is missing from index.html does not fail loudly: the app just
// throws "Members is not defined" when someone clicks it. Every component file must be loaded.
func TestEveryUIComponentIsLoadedByThePage(t *testing.T) {
	page, err := os.ReadFile("ui/index.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"ui/js/components", "ui/js/views"} {
		files, _ := filepath.Glob(dir + "/*.jsx")
		if len(files) == 0 {
			t.Fatalf("no components found in %s", dir)
		}
		for _, f := range files {
			if !strings.Contains(string(page), "/"+strings.TrimPrefix(f, "ui/")) {
				t.Errorf("%s is not loaded by ui/index.html", f)
			}
		}
	}
}
