package main

import (
	"regexp"
	"strings"
	"testing"
)

// The page is one static document plus a script that looks elements up by id.
// A script that asks for an element the markup no longer has throws during
// startup and the visitor sees a blank page with only the footer, so every id
// the script uses must exist in the markup.
func TestEventPageScriptOnlyUsesElementsThatExist(t *testing.T) {
	page := eventPage
	js := page[strings.Index(page, "<script>"):]
	markup := page[:strings.Index(page, "<script>")]

	have := map[string]bool{}
	for _, m := range regexp.MustCompile(`id="([^"]+)"`).FindAllStringSubmatch(markup, -1) {
		have[m[1]] = true
	}
	for _, m := range regexp.MustCompile(`\$\("([^"]+)"\)`).FindAllStringSubmatch(js, -1) {
		if !have[m[1]] {
			t.Errorf("the script uses $(%q) but the page has no element with that id", m[1])
		}
	}
	if len(have) < 30 {
		t.Errorf("suspiciously few ids found in the markup (%d): did the page structure change?", len(have))
	}
}
