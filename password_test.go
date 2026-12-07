package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestConfigFloorAndDefaults(t *testing.T) {
	if err := (driveConfig{PasswordMin: 4}).validate(); err == nil || !strings.Contains(err.Error(), "8") {
		t.Errorf("a minimum below bkn's own floor can never be honoured and must be refused: %v", err)
	}
	if err := (driveConfig{PasswordMin: 8}).validate(); err != nil {
		t.Errorf("8 is fine: %v", err)
	}
	if err := (driveConfig{PasswordMin: 500}).validate(); err == nil {
		t.Error("an absurd minimum must be refused")
	}
	if (driveConfig{PasswordMin: 3}).effectiveMin() != 8 || (driveConfig{PasswordMin: 12}).effectiveMin() != 12 {
		t.Error("the enforced minimum is never below bkn's floor")
	}
	// bkn unreachable and nothing cached: defaults, not a crash and not "no policy"
	bkn = &bknClient{Base: "http://127.0.0.1:1", HTTP: &http.Client{Timeout: time.Second}}
	resetConfigCache()
	if c := currentConfig(); c.PasswordMin != 8 || c.RevokeOtherSessions {
		t.Errorf("defaults: %+v", c)
	}
}

// the checks that need no bkn at all
func TestPasswordEndpointRefusals(t *testing.T) {
	t.Setenv("BKN_DRIVE_STATE", filepath.Join(t.TempDir(), "sessions.json"))
	sessions = newSessions(time.Hour)
	bkn = &bknClient{Base: "http://127.0.0.1:1", HTTP: &http.Client{Timeout: time.Second}} // never reached
	resetConfigCache()
	passwordByAccount.reset()
	t.Setenv("BKN_DRIVE_EVENT_EMAIL", "service@example.test")

	login := func(email string) *http.Cookie {
		rec := httptest.NewRecorder()
		sessions.create(rec, httptest.NewRequest("GET", "/", nil), &session{Email: email, Access: "x", Refresh: "y"}, false)
		return rec.Result().Cookies()[0]
	}
	post := func(c *http.Cookie, body string, hdr ...string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/api/password", strings.NewReader(body))
		if c != nil {
			req.AddCookie(c)
		}
		req.Header.Set("Content-Type", "application/json")
		for i := 0; i+1 < len(hdr); i += 2 {
			req.Header.Set(hdr[i], hdr[i+1])
		}
		rec := httptest.NewRecorder()
		handlePassword(rec, req)
		return rec
	}

	if rec := post(nil, `{"current":"a","new":"bbbbbbbbbb"}`); rec.Code != 401 {
		t.Errorf("signed out: %d", rec.Code)
	}
	svc := login("service@example.test")
	if rec := post(svc, `{"current":"a","new":"bbbbbbbbbbbb"}`); rec.Code != 403 || !strings.Contains(rec.Body.String(), "managed by the server") {
		t.Errorf("the service account's password lives in a file the galleries read: %d %s", rec.Code, rec.Body.String())
	}
	user := login("person@example.test")
	for name, body := range map[string]string{
		"too short":        `{"current":"old-password","new":"short"}`,
		"seven characters": `{"current":"old-password","new":"1234567"}`,
		"same as current":  `{"current":"same-password-1","new":"same-password-1"}`,
		"absurdly long":    `{"current":"old-password","new":"` + strings.Repeat("x", 300) + `"}`,
		"not JSON":         `new=1`,
	} {
		if rec := post(user, body); rec.Code != 400 {
			t.Errorf("%s must be a 400, got %d %s", name, rec.Code, rec.Body.String())
		}
	}
	if rec := post(user, `{"current":"a","new":"bbbbbbbbbbbb"}`, "Origin", "https://evil.example"); rec.Code != 403 {
		t.Errorf("a cross-site request must be refused: %d", rec.Code)
	}
	req := httptest.NewRequest("POST", "/api/password", strings.NewReader("current=a&new=b"))
	req.AddCookie(user)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	handlePassword(rec, req)
	if rec.Code != 415 {
		t.Errorf("a form post must be refused: %d", rec.Code)
	}
}

func TestDropOthersKeepsTheCurrentSession(t *testing.T) {
	t.Setenv("BKN_DRIVE_STATE", filepath.Join(t.TempDir(), "sessions.json"))
	sessions = newSessions(time.Hour)
	mk := func(email string) string {
		rec := httptest.NewRecorder()
		sessions.create(rec, httptest.NewRequest("GET", "/", nil), &session{Email: email, Access: "x", Refresh: "y"}, false)
		return rec.Result().Cookies()[0].Value
	}
	keep, other1, other2, stranger := mk("Me@Example.test"), mk("me@example.test"), mk("ME@example.test"), mk("someone-else@example.test")
	if n := sessions.dropOthers("me@example.test", keep); n != 2 {
		t.Errorf("dropped %d, want 2", n)
	}
	for id, want := range map[string]bool{keep: true, other1: false, other2: false, stranger: true} {
		if _, ok := sessions.peek(id); ok != want {
			t.Errorf("session %.6s present=%v want %v", id, ok, want)
		}
	}
}
