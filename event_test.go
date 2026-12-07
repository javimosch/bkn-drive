package main

import "testing"

func TestParseRange(t *testing.T) {
	cases := []struct {
		h          string
		total      int64
		start, end int64
		ok         bool
	}{
		{"bytes=0-99", 1000, 0, 99, true},
		{"bytes=900-", 1000, 900, 999, true},
		{"bytes=-100", 1000, 900, 999, true},
		{"bytes=0-5000", 1000, 0, 999, true}, // end clamps to the file
		{"bytes=1000-", 1000, 0, 0, false},   // past the end: serve whole
		{"bytes=0-1,5-9", 1000, 0, 0, false}, // multi-range: serve whole
		{"", 1000, 0, 0, false},
		{"bytes=5-2", 1000, 0, 0, false},
		{"bytes=0-9", -1, 0, 0, false}, // unknown length
	}
	for _, c := range cases {
		s, e, ok := parseRange(c.h, c.total)
		if ok != c.ok || (ok && (s != c.start || e != c.end)) {
			t.Errorf("parseRange(%q,%d) = %d,%d,%v want %d,%d,%v", c.h, c.total, s, e, ok, c.start, c.end, c.ok)
		}
	}
}

func TestStoredName(t *testing.T) {
	n, ct, ok := storedName("IMG 0001 (été).JPG")
	if !ok || ct != "image/jpeg" || !validStoredName(n) {
		t.Fatalf("got %q %q %v", n, ct, ok)
	}
	a, _, _ := storedName("IMG_1.jpg")
	b, _, _ := storedName("IMG_1.jpg")
	if a == b {
		t.Error("two uploads of the same name must not collide")
	}
	for _, bad := range []string{"evil.exe", "page.html", "x.svg", "noext", "a.jpg.php"} {
		if _, _, ok := storedName(bad); ok {
			t.Errorf("%q must be refused", bad)
		}
	}
	for _, bad := range []string{"../a.jpg", "a/b.jpg", ".hidden.jpg", "", "a.exe"} {
		if validStoredName(bad) {
			t.Errorf("%q must not be a valid stored name", bad)
		}
	}
}

func TestPasswordHash(t *testing.T) {
	if hashPw("s1", "pw") == hashPw("s2", "pw") || hashPw("s1", "pw") != hashPw("s1", "pw") {
		t.Error("hash must be salted and deterministic")
	}
}

func TestDeleteConfirmsDefaultsToTwo(t *testing.T) {
	for _, c := range []struct{ in, want int }{{0, 2}, {1, 1}, {2, 2}, {7, 2}} {
		if got := deleteConfirms(&Event{Confirm: c.in}); got != c.want {
			t.Errorf("Confirm=%d -> %d, want %d", c.in, got, c.want)
		}
	}
}
