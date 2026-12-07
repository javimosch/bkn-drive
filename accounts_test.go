package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Accounts: changing your own password, against a real bkn.

// post sends JSON with the user's session cookie.
func (u *itUser) post(path string, body any) (int, map[string]any) {
	raw, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", u.e.web.URL+path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	code, text := u.do(req)
	var out map[string]any
	_ = json.Unmarshal([]byte(text), &out)
	return code, out
}

// session returns this browser's server-side session.
func (u *itUser) session() (string, *session) {
	base, _ := url.Parse(u.e.web.URL)
	for _, c := range u.client.Jar.Cookies(base) {
		if c.Name == sessionCookie {
			s, _ := sessions.peek(c.Value)
			return c.Value, s
		}
	}
	return "", nil
}

// changePassword asks to change it; on success the user's remembered password follows.
func (u *itUser) changePassword(next string) (int, map[string]any) {
	code, out := u.post("/api/password", map[string]string{"current": u.pw, "new": next})
	if code == 200 {
		u.pw = next
	}
	return code, out
}

// another browser for the same account
func (u *itUser) anotherBrowser() *itUser {
	return (&itUser{e: u.e, email: u.email, pw: u.pw, id: u.id}).web()
}

func errType(out map[string]any) string {
	e, _ := out["error"].(map[string]any)
	s, _ := e["type"].(string)
	return s
}

func adminTokenFile(t *testing.T, e *itEnv) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "admin.token")
	if err := os.WriteFile(p, []byte(e.admin+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BKN_DRIVE_ADMIN_TOKEN_FILE", p)
}

func TestPasswordChangeEndToEnd(t *testing.T) {
	e := newITEnv(t)
	u := e.newAccount("pw-user@example.test").web()

	// a wrong CURRENT password is a mistake, not an expired session: it must not sign the person out
	code, out := u.post("/api/password", map[string]string{"current": "not-my-password", "new": "a-fine-new-password"})
	if code != 403 || errType(out) != "wrong_password" {
		t.Errorf("wrong current password: %d %v", code, out)
	}
	if !meSignedIn(u) {
		t.Fatal("a wrong current password signed the person out: bkn's two kinds of 401 were confused")
	}
	// the policy
	if code, out := u.post("/api/password", map[string]string{"current": u.pw, "new": "1234567"}); code != 400 || errType(out) != "weak_password" {
		t.Errorf("seven characters: %d %v", code, out)
	}

	before, _ := u.session()
	_, sBefore := u.session()
	oldRefresh := sBefore.Refresh
	oldPw := u.pw
	if code, out := u.changePassword("brand-new-pass-1"); code != 200 || out["ok"] != true {
		t.Fatalf("change: %d %v", code, out)
	}

	// the old password is dead, the new one works
	for pw, want := range map[string]int{oldPw: 401, "brand-new-pass-1": 200} {
		body, _ := json.Marshal(map[string]string{"email": u.email, "password": pw})
		resp, err := http.Post(e.web.URL+"/api/login", "application/json", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("login with %q: %d, want %d", pw, resp.StatusCode, want)
		}
	}

	// this session was ended by bkn along with every other one: it must have been
	// re-established, or the person is signed out when the access token expires
	if !meSignedIn(u) {
		t.Fatal("the session that changed the password is no longer signed in")
	}
	if _, err := bkn.Refresh(oldRefresh); err == nil {
		t.Error("bkn should have ended the old refresh token: this test's assumption about bkn no longer holds")
	}
	id, now := u.session()
	if id != before {
		t.Error("the cookie session should be kept, with new tokens")
	}
	if now.Refresh == oldRefresh {
		t.Fatal("the stored refresh token was not replaced: the session would die within 15 minutes")
	}
	if _, err := bkn.Refresh(now.Refresh); err != nil {
		t.Errorf("the replacement refresh token does not work: %v", err)
	}
}

func TestOtherSessionsFollowThePolicy(t *testing.T) {
	e := newITEnv(t)
	adminTokenFile(t, e)

	// default: other browsers are not dropped by us (bkn still ends their tokens, so they lapse
	// within the access token's lifetime)
	a := e.newAccount("multi@example.test").web()
	b := a.anotherBrowser()
	_, sB := b.session()
	if code, out := a.changePassword("first-new-password"); code != 200 {
		t.Fatalf("change: %d %v", code, out)
	}
	if _, ok := sessions.peek(cookieOf(b)); !ok {
		t.Error("by default the other session must not be dropped immediately")
	}
	if _, err := bkn.Refresh(sB.Refresh); err == nil {
		t.Error("bkn must have ended the other session's refresh token")
	}

	// revoke_other_sessions=true: the other browser is signed out at once
	if err := writeConfig(driveConfig{PasswordMin: 8, RevokeOtherSessions: true}); err != nil {
		t.Fatal(err)
	}
	resetConfigCache()
	c := a.anotherBrowser()
	d := a.anotherBrowser()
	if !meSignedIn(d) {
		t.Fatal("test setup")
	}
	code, out := c.changePassword("second-new-password")
	if code != 200 || out["others_signed_out_immediately"] != true {
		t.Fatalf("change: %d %v", code, out)
	}
	if meSignedIn(d) {
		t.Error("with revoke_other_sessions the other browser must be signed out immediately")
	}
	if !meSignedIn(c) {
		t.Error("the browser that changed the password must stay signed in")
	}
}

func cookieOf(u *itUser) string { id, _ := u.session(); return id }

func TestPasswordMinimumFollowsTheInstanceConfig(t *testing.T) {
	e := newITEnv(t)
	adminTokenFile(t, e)
	u := e.newAccount("policy@example.test").web()

	if err := writeConfig(driveConfig{PasswordMin: 4}); err == nil {
		t.Error("a minimum under bkn's floor must be refused")
	}
	if err := writeConfig(driveConfig{PasswordMin: 12}); err != nil {
		t.Fatal(err)
	}
	resetConfigCache()
	if cfg, err := fetchConfig(e.bknURL); err != nil || cfg.PasswordMin != 12 {
		t.Fatalf("the policy did not round-trip through bkn: %+v %v", cfg, err)
	}
	_, me := u.get("/api/me")
	if !strings.Contains(strings.ReplaceAll(me, " ", ""), `"password_min":12`) {
		t.Errorf("the UI is told the minimum from the same policy: %s", me)
	}
	if code, out := u.changePassword("only-ten-ch"); code != 400 || !strings.Contains(toJSON(out), "12") {
		t.Errorf("11 characters under a minimum of 12: %d %v", code, out)
	}
	if code, out := u.changePassword("twelve-chars!"); code != 200 {
		t.Errorf("13 characters should pass: %d %v", code, out)
	}
}

func TestPasswordGuessingIsLimited(t *testing.T) {
	e := newITEnv(t)
	u := e.newAccount("guess@example.test").web()
	var last int
	for i := 0; i < 6; i++ {
		last, _ = u.post("/api/password", map[string]string{"current": "wrong-guess-" + string(rune('a'+i)), "new": "a-fine-new-password"})
		if i < 5 && last != 403 {
			t.Fatalf("attempt %d: %d", i+1, last)
		}
	}
	if last != 429 {
		t.Errorf("the sixth wrong attempt must be rate limited, got %d", last)
	}
	// our limit is below bkn's own (10), so the account itself is not locked out of signing in
	body, _ := json.Marshal(map[string]string{"email": u.email, "password": u.pw})
	resp, err := http.Post(e.web.URL+"/api/login", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Errorf("guessing through the password form locked the real owner out of signing in: %d", resp.StatusCode)
	}
}
