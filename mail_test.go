package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeMail stands in for the mail provider: it records what bkn's scripts send.
type fakeMail struct {
	mu   sync.Mutex
	sent []map[string]any
	gets int
	auth string
	fail bool
	srv  *httptest.Server
}

func newFakeMail(t *testing.T) *fakeMail {
	f := &fakeMail{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.Method == "GET" {
			f.gets++
			return
		}
		f.auth = r.Header.Get("Authorization")
		if f.fail {
			http.Error(w, "nope", 500)
			return
		}
		var m map[string]any
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &m)
		f.sent = append(f.sent, m)
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{"id":"x"}`))
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeMail) count() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.sent) }

// lastLink returns the token in the most recent message to the address.
func (f *fakeMail) token(to string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.sent) - 1; i >= 0; i-- {
		if rcpt, _ := f.sent[i]["to"].([]any); len(rcpt) == 1 && rcpt[0] == to {
			m := regexp.MustCompile(`/invite/([0-9a-f]{48})`).FindStringSubmatch(f.sent[i]["text"].(string))
			if m != nil {
				return m[1]
			}
		}
	}
	return ""
}

func (e *itEnv) configureMail(f *fakeMail, lang string) {
	cfg, _ := json.Marshal(map[string]string{"key": "re_test_key", "from": "no-reply@example.test",
		"link_base": "https://drive.example.test", "lang": lang, "api": f.srv.URL + "/emails"})
	e.cli(string(cfg), "kv", "set", "drive.mail", "--type", "encrypted", "--stdin")
}

func (e *itEnv) forgot(email string) (int, map[string]any) {
	p := &itUser{e: e, client: noRedirectClient()}
	return p.post("/api/forgot", map[string]string{"email": email})
}

func TestInviteEmailAndForgotPassword(t *testing.T) {
	e := newITEnv(t)
	a := e.tenant("ta")
	f := newFakeMail(t)

	// not configured: invitations still work (link returned), and forgot says so honestly
	_, inv := e.operator(map[string]any{"op": "create", "email": "nomail@example.test", "group": gid(a), "send": true})
	if inv["emailed"] != false || inv["token"] == nil {
		t.Errorf("without mail config the link must still be returned: %v", inv)
	}
	if code, _ := e.forgot(a.member.email); code != 503 {
		t.Errorf("forgot without mail configured: %d", code)
	}

	e.configureMail(f, "fr")
	_, inv = e.operator(map[string]any{"op": "create", "email": "mailed@example.test", "group": gid(a), "send": true})
	if inv["emailed"] != true || f.count() != 1 {
		t.Fatalf("invitation email: %v sent=%d", inv, f.count())
	}
	if f.auth != "Bearer re_test_key" || f.sent[0]["from"] != "no-reply@example.test" {
		t.Errorf("auth/from wrong: %q %v", f.auth, f.sent[0]["from"])
	}
	text := f.sent[0]["text"].(string)
	if !strings.Contains(text, "https://drive.example.test/invite/"+inv["token"].(string)) || !strings.Contains(text, "Ouvrez ce lien") {
		t.Errorf("the mail must carry the full link, in the configured language: %q", text)
	}
	// the key never reaches what bkn lists or the operator sees
	_, all := e.operator(map[string]any{"op": "list"})
	if strings.Contains(toJSON(all), "re_test_key") || strings.Contains(toJSON(inv), "re_test_key") {
		t.Error("the mail key leaked")
	}
	// a provider failure does not undo the invitation
	f.fail = true
	_, inv = e.operator(map[string]any{"op": "create", "email": "failmail@example.test", "group": gid(a), "send": true})
	if inv["emailed"] != false || inv["token"] == nil {
		t.Errorf("provider failure must report emailed=false but keep the invitation: %v", inv)
	}
	f.fail = false

	// forgot: identical answer for known and unknown addresses; only the known one gets mail
	before := f.count()
	c1, o1 := e.forgot(a.member.email)
	c2, o2 := e.forgot("ghost@example.test")
	if c1 != 200 || c2 != 200 || toJSON(o1) != toJSON(o2) {
		t.Errorf("answers differ: %d %v / %d %v", c1, o1, c2, o2)
	}
	if f.count() != before+1 || f.gets != 1 {
		t.Errorf("exactly one reset mail, and the unknown address must do comparable outbound work: sent=%d gets=%d", f.count()-before, f.gets)
	}
	if strings.Contains(toJSON(o1), f.token(a.member.email)) {
		t.Error("the reset token came back through the web server")
	}
	// cooldown: a second request within minutes sends nothing
	e.forgot(a.member.email)
	if f.count() != before+1 {
		t.Error("the per-address cooldown did not hold")
	}
	// the service account is never mailed
	e.cli("", "kv", "set", "drive.service_email", "svc@example.test")
	e.newAccount("svc@example.test")
	e.forgot("svc@example.test")
	if f.token("svc@example.test") != "" {
		t.Error("the service account was sent a reset link")
	}

	// the mailed link works, and ends the old password
	tok := f.token(a.member.email)
	old := a.member.pw
	if code, out, _ := e.accept(tok, "reset-by-email-pw1"); code != 200 {
		t.Fatalf("accept mailed reset: %d %v", code, out)
	}
	if canLogin(e, a.member.email, old) || !canLogin(e, a.member.email, "reset-by-email-pw1") {
		t.Error("password was not replaced")
	}
	if code, _, _ := e.accept(tok, "another-pw-12345"); code != 404 {
		t.Error("a used reset link worked twice")
	}
}

func TestForgotLinkLastsAboutAnHour(t *testing.T) {
	e := newITEnv(t)
	a := e.tenant("ta")
	f := newFakeMail(t)
	e.configureMail(f, "en")
	e.forgot(a.member.email)
	_, all := e.operator(map[string]any{"op": "list"})
	found := false
	for _, r := range all["invites"].([]any) {
		m := r.(map[string]any)
		if m["email"] != a.member.email || m["kind"] != "reset" {
			continue
		}
		found = true
		exp, _ := time.Parse(time.RFC3339, m["expires_at"].(string))
		if d := time.Until(exp); d < 50*time.Minute || d > 61*time.Minute {
			t.Errorf("a self-service reset link must last about an hour, got %v", d)
		}
		if m["created_by"] != "self" {
			t.Errorf("created_by: %v", m["created_by"])
		}
	}
	if !found {
		t.Fatal("no reset record")
	}
}

func TestGroupOwnerInviteMailIsCapped(t *testing.T) {
	e := newITEnv(t)
	a := e.tenant("ta")
	f := newFakeMail(t)
	e.configureMail(f, "en")
	sent := 0
	for i := 0; i < 25; i++ {
		code, out := a.admin.post("/api/invites", map[string]any{"email": "bulk" + string(rune('a'+i)) + "@example.test", "group": gid(a), "send": true})
		if code == 200 && out["ok"] == true {
			sent++
		}
	}
	if sent != 20 {
		t.Errorf("a group owner may send 20 invitation emails an hour, got %d", sent)
	}
}

// An unreachable provider (connection refused, not an HTTP error) must not lose the invitation.
func TestUnreachableMailProviderKeepsTheInvitation(t *testing.T) {
	e := newITEnv(t)
	a := e.tenant("ta")
	f := newFakeMail(t)
	e.configureMail(f, "en")
	f.srv.Close() // nothing listens any more
	code, inv := e.operator(map[string]any{"op": "create", "email": "down@example.test", "group": gid(a), "send": true})
	if code != 200 || inv["emailed"] != false || inv["token"] == nil {
		t.Fatalf("an unreachable provider must report emailed=false and keep the invitation: %d %v", code, inv)
	}
	if code, _, _ := e.accept(inv["token"].(string), "long-enough-password"); code != 200 {
		t.Errorf("the link must still work: %d", code)
	}
	// forgot must still answer normally
	if code, out := e.forgot(a.member.email); code != 200 || out["ok"] != true {
		t.Errorf("forgot with an unreachable provider: %d %v", code, out)
	}
}
