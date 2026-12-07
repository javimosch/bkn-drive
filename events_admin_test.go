package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestEventState(t *testing.T) {
	yesterday := time.Now().UTC().AddDate(0, 0, -1).Format("2006-01-02")
	tomorrow := time.Now().UTC().AddDate(0, 0, 1).Format("2006-01-02")
	cases := []struct {
		ev         *Event
		state      string
		up         bool
		deleteMode string
	}{
		{&Event{Upload: true, Delete: "any"}, "open", true, "any"},
		{&Event{Upload: true, Delete: "own", Status: "closed"}, "closed", false, "none"},
		{&Event{Upload: true, Delete: "any", Status: "archived"}, "archived", false, "none"},
		{&Event{Upload: true, Delete: "any", ClosesAt: tomorrow}, "open", true, "any"},
		{&Event{Upload: true, Delete: "any", ClosesAt: yesterday}, "closed", false, "none"},
		{&Event{Upload: true, Delete: "any", ClosesAt: "garbage"}, "open", true, "any"},
		{&Event{Upload: false, Delete: "any"}, "open", false, "any"},
	}
	for i, c := range cases {
		ev := c.ev
		if ev.state() != c.state || ev.uploadsOpen() != c.up || ev.deleteMode() != c.deleteMode {
			t.Errorf("case %d: state=%s up=%v delete=%s", i, ev.state(), ev.uploadsOpen(), ev.deleteMode())
		}
	}
}

// setup gives a temp events file, a session store, and a signed-in cookie per email.
func adminSetup(t *testing.T) func(email string) *http.Cookie {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("BKN_DRIVE_STATE", filepath.Join(dir, "sessions.json"))
	t.Setenv("BKN_DRIVE_EVENTS_FILE", filepath.Join(dir, "events.json"))
	t.Setenv("BKN_DRIVE_SUPERADMIN", " Boss@Example.org ")
	sessions = newSessions(time.Hour)
	evStore = newEventStore()
	svc = nil
	apiByIP.reset()
	return func(email string) *http.Cookie {
		rec := httptest.NewRecorder()
		sessions.create(rec, httptest.NewRequest("GET", "/", nil), &session{Email: email, Access: "x", Refresh: "y"}, false)
		return rec.Result().Cookies()[0]
	}
}

func call(c *http.Cookie, method, path, body string, hdr ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if c != nil {
		req.AddCookie(c)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	rec := httptest.NewRecorder()
	handleEventsAPI(rec, req)
	return rec
}

func TestAdminAllowlistAndCrossSiteGuards(t *testing.T) {
	login := adminSetup(t)
	if rec := call(nil, "GET", "/api/events", ""); rec.Code != 401 {
		t.Errorf("signed out: %d", rec.Code)
	}
	if rec := call(login("stranger@example.org"), "GET", "/api/events", ""); rec.Code != 403 {
		t.Errorf("not an admin: %d", rec.Code)
	}
	boss := login("boss@example.org") // the allowlist is case- and space-insensitive
	if rec := call(boss, "GET", "/api/events", ""); rec.Code != 200 {
		t.Errorf("admin: %d", rec.Code)
	}
	// a form post from another site: wrong content type, then wrong origin
	req := httptest.NewRequest("POST", "/api/events", strings.NewReader(`slug=x`))
	req.AddCookie(boss)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	handleEventsAPI(rec, req)
	if rec.Code != 415 {
		t.Errorf("form post must be refused: %d", rec.Code)
	}
	rec = call(boss, "POST", "/api/events", `{"slug":"party"}`, "Origin", "https://evil.example")
	if rec.Code != 403 {
		t.Errorf("foreign origin must be refused: %d", rec.Code)
	}
	if len(evStore.all()) != 0 {
		t.Error("a refused request must not create anything")
	}
	if !isSuperadmin("BOSS@example.org") || isSuperadmin("") || isSuperadmin("other@example.org") {
		t.Error("allowlist matching")
	}
}

func TestEventLifecycleThroughTheAPI(t *testing.T) {
	login := adminSetup(t)
	boss := login("boss@example.org")
	body := func(rec *httptest.ResponseRecorder) map[string]any {
		var m map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &m)
		return m
	}

	// create, with defaults and an owner
	rec := call(boss, "POST", "/api/events", `{"slug":" Spring-Fair-2027 ","title":"Spring fair"}`)
	if rec.Code != 201 {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	ev := evStore.get("spring-fair-2027")
	if ev == nil || ev.Owner != "boss@example.org" || !ev.View || !ev.Upload || ev.Delete != "own" || ev.Title != "Spring fair" {
		t.Fatalf("stored event: %+v", ev)
	}

	// the same name again: 409 with free alternatives
	rec = call(boss, "POST", "/api/events", `{"slug":"spring-fair-2027"}`)
	m := body(rec)
	sug, _ := m["error"].(map[string]any)["suggestions"].([]any)
	if rec.Code != 409 || len(sug) != 3 || sug[0] != "spring-fair-2027-2" {
		t.Errorf("collision: %d %v", rec.Code, m)
	}
	// bad names
	for _, bad := range []string{`""`, `"A"`, `"has space"`, `"-x"`, `"é"`} {
		if rec := call(boss, "POST", "/api/events", `{"slug":`+bad+`}`); rec.Code != 400 {
			t.Errorf("slug %s should be refused: %d", bad, rec.Code)
		}
	}

	// update: settings, password, closing date, validation
	rec = call(boss, "POST", "/api/events/spring-fair-2027", `{"view":false,"delete":"any","delete_confirm":1,"lang":"fr","password":"hunter2","closes_at":"2099-01-01"}`)
	ev = evStore.get("spring-fair-2027")
	if rec.Code != 200 || ev.View || ev.Delete != "any" || ev.Confirm != 1 || ev.Lang != "fr" || ev.ClosesAt != "2099-01-01" || ev.PwHash == "" {
		t.Fatalf("update: %d %+v", rec.Code, ev)
	}
	if hashPw(ev.PwSalt, "hunter2") != ev.PwHash {
		t.Error("password not stored as a salted hash")
	}
	if strings.Contains(rec.Body.String(), "hunter2") || strings.Contains(rec.Body.String(), ev.PwHash) {
		t.Error("a password or its hash must never be returned")
	}
	for _, bad := range []string{`{"delete":"everyone"}`, `{"delete_confirm":3}`, `{"lang":"de"}`, `{"status":"deleted"}`, `{"closes_at":"soon"}`, `{"password":"abc"}`} {
		if rec := call(boss, "POST", "/api/events/spring-fair-2027", bad); rec.Code != 400 {
			t.Errorf("%s should be refused: %d", bad, rec.Code)
		}
	}
	// password kept when omitted, cleared on request
	call(boss, "POST", "/api/events/spring-fair-2027", `{"title":"x"}`)
	if evStore.get("spring-fair-2027").PwHash == "" {
		t.Error("an update without a password must keep it")
	}
	call(boss, "POST", "/api/events/spring-fair-2027", `{"clear_password":true}`)
	if evStore.get("spring-fair-2027").PwHash != "" {
		t.Error("clear_password must remove it")
	}

	// close, archive (link off), reopen
	call(boss, "POST", "/api/events/spring-fair-2027", `{"status":"closed"}`)
	if st := evStore.get("spring-fair-2027").state(); st != "closed" {
		t.Errorf("closed: %s", st)
	}
	call(boss, "POST", "/api/events/spring-fair-2027", `{"status":"archived"}`)
	pub := httptest.NewRecorder()
	handleEvent(pub, httptest.NewRequest("GET", "/e/spring-fair-2027/api/info", nil))
	if pub.Code != 404 {
		t.Errorf("an archived event must be a 404 for visitors: %d", pub.Code)
	}
	call(boss, "POST", "/api/events/spring-fair-2027", `{"status":"open"}`)
	pub = httptest.NewRecorder()
	handleEvent(pub, httptest.NewRequest("GET", "/e/spring-fair-2027/api/info", nil))
	if pub.Code != 200 {
		t.Errorf("reopened: %d", pub.Code)
	}

	// delete needs the name typed back
	if rec := call(boss, "POST", "/api/events/spring-fair-2027/delete", `{"confirm":"nope"}`); rec.Code != 400 || evStore.get("spring-fair-2027") == nil {
		t.Errorf("delete without confirmation: %d", rec.Code)
	}
	if rec := call(boss, "POST", "/api/events/spring-fair-2027/delete", `{"confirm":"spring-fair-2027","files":"keep"}`); rec.Code != 200 || evStore.get("spring-fair-2027") != nil {
		t.Errorf("delete: %d", rec.Code)
	}
	if rec := call(boss, "POST", "/api/events/spring-fair-2027", `{"title":"x"}`); rec.Code != 404 {
		t.Errorf("update of a deleted event: %d", rec.Code)
	}
}
