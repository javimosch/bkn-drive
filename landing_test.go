package main

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func setupRoot(t *testing.T) http.HandlerFunc {
	t.Helper()
	t.Setenv("BKN_DRIVE_STATE", filepath.Join(t.TempDir(), "sessions.json"))
	sessions = newSessions(time.Hour)
	ui, _ := fs.Sub(uiFiles, "ui")
	// the "app" is a marker so the test can tell the drive from the landing page
	return rootHandler(ui, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("APP:" + r.URL.Path))
	}))
}

func get(h http.HandlerFunc, path string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest("GET", path, nil)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	h(rec, req)
	return rec
}

func TestRootShowsLandingWhenSignedOut(t *testing.T) {
	h := setupRoot(t)
	body := get(h, "/").Body.String()
	if !strings.Contains(body, `href="/login"`) || strings.HasPrefix(body, "APP:") {
		t.Errorf("signed out, / must show the landing page with a sign-in link: %.120s", body)
	}
	if login := get(h, "/login").Body.String(); !strings.Contains(login, `id="root"`) {
		t.Errorf("/login must serve the app shell: %.120s", login)
	}
	if other := get(h, "/css/app.css").Body.String(); other != "APP:/css/app.css" {
		t.Errorf("other paths go to the static handler: %q", other)
	}
}

func TestRootShowsAppWhenSignedIn(t *testing.T) {
	h := setupRoot(t)
	rec := httptest.NewRecorder()
	sessions.create(rec, httptest.NewRequest("GET", "/", nil), &session{Email: "a@b.c", Access: "x", Refresh: "y"}, false)
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatal("no session cookie issued")
	}
	if body := get(h, "/", cookies[0]).Body.String(); !strings.Contains(body, `id="root"`) || strings.Contains(body, "Sign in") {
		t.Errorf("signed in, / must be the drive app shell: %.80s", body)
	}
}

func TestCustomLandingFile(t *testing.T) {
	h := setupRoot(t)
	p := filepath.Join(t.TempDir(), "mine.html")
	os.WriteFile(p, []byte("<h1>Custom front page</h1>"), 0o644)
	t.Setenv("BKN_DRIVE_LANDING_FILE", p)
	if body := get(h, "/").Body.String(); body != "<h1>Custom front page</h1>" {
		t.Errorf("custom landing not used: %q", body)
	}
	os.WriteFile(p, []byte("edited"), 0o644) // read per request: no restart needed
	if body := get(h, "/").Body.String(); body != "edited" {
		t.Errorf("edits not picked up: %q", body)
	}
	t.Setenv("BKN_DRIVE_LANDING_FILE", "/nonexistent/x.html")
	if body := get(h, "/").Body.String(); !strings.Contains(body, "Sign in") {
		t.Errorf("a missing file must fall back to the built-in page")
	}
}

func TestServiceAccountCannotSignIn(t *testing.T) {
	t.Setenv("BKN_DRIVE_EVENT_EMAIL", "Events@Example.org")
	for _, e := range []string{"events@example.org", " EVENTS@example.ORG "} {
		if !isServiceAccount(e) {
			t.Errorf("%q must be the service account", e)
		}
	}
	if isServiceAccount("someone@example.org") || isServiceAccount("") {
		t.Error("other accounts must be able to sign in")
	}
	t.Setenv("BKN_DRIVE_EVENT_EMAIL", "")
	if isServiceAccount("events@example.org") {
		t.Error("with no service account configured nothing is blocked")
	}
}

func TestLoginHandlerNeverContactsBknForServiceAccount(t *testing.T) {
	t.Setenv("BKN_DRIVE_EVENT_EMAIL", "events@example.org")
	loginByIP.reset()
	loginByAccount.reset()
	bkn = nil // any attempt to reach bkn would panic: the point of the test
	req := httptest.NewRequest("POST", "/api/login", strings.NewReader(`{"email":"events@example.org","password":"guess"}`))
	rec := httptest.NewRecorder()
	handleLogin(rec, req)
	if rec.Code != 401 || !strings.Contains(rec.Body.String(), "wrong email or password") {
		t.Errorf("want the generic 401, got %d %s", rec.Code, rec.Body.String())
	}
}

func TestCreditFragment(t *testing.T) {
	h := setupRoot(t)
	// no file: the marker disappears and only the project link remains
	for _, path := range []string{"/login"} {
		b := get(h, path).Body.String()
		if strings.Contains(b, "<!--credit-->") || !strings.Contains(b, "github.com/javimosch/bkn-drive") {
			t.Errorf("%s without a credit file: %.200s", path, b)
		}
	}
	p := filepath.Join(t.TempDir(), "credit.html")
	os.WriteFile(p, []byte(`<span id="my-credit">by Example Org</span>`), 0o644)
	t.Setenv("BKN_DRIVE_CREDIT_FILE", p)
	if b := get(h, "/login").Body.String(); !strings.Contains(b, `<span id="my-credit">by Example Org</span>`) {
		t.Errorf("credit not injected into the app footer")
	}
	if creditHTML() != `<span id="my-credit">by Example Org</span>` {
		t.Errorf("event pages get the same fragment")
	}
}

func TestPageLangDefault(t *testing.T) {
	t.Setenv("BKN_DRIVE_DEFAULT_LANG", "")
	if pageLang(&Event{}) != "en" {
		t.Error("English unless told otherwise")
	}
	t.Setenv("BKN_DRIVE_DEFAULT_LANG", "fr")
	if pageLang(&Event{}) != "fr" || pageLang(&Event{Lang: "en"}) != "en" {
		t.Error("instance default, overridden per event")
	}
	t.Setenv("BKN_DRIVE_DEFAULT_LANG", "xx")
	if pageLang(&Event{}) != "en" {
		t.Error("an unknown language falls back to English")
	}
}
