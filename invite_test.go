package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

// Invitations, end to end against a real bkn: the scripts inside it, the public hook, and the
// web page and API in front.

// scriptAs runs a bkn script with the given bearer token and returns the status and the value
// (or the script's own error message under "error").
func (e *itEnv) scriptAs(token, name string, input map[string]any) (int, map[string]any) {
	e.t.Helper()
	raw, _ := json.Marshal(input)
	req, _ := http.NewRequest("POST", e.bknURL+"/v1/script/"+name+"/run", bytes.NewReader(raw))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	var res struct {
		OK    bool           `json:"ok"`
		Value map[string]any `json:"value"`
		Run   struct {
			Error string `json:"error"`
		} `json:"run"`
	}
	_ = json.Unmarshal(body, &res)
	if res.Value == nil {
		res.Value = map[string]any{}
	}
	if !res.OK || res.Run.Error != "" {
		res.Value["error"] = unwrapThrow(res.Run.Error)
		return 422, res.Value
	}
	return 200, res.Value
}

func (e *itEnv) operator(input map[string]any) (int, map[string]any) {
	return e.scriptAs(e.admin, "drive-invite", input)
}

func (e *itEnv) cliTry(args ...string) (string, error) {
	cmd := exec.Command(e.bin, args...)
	cmd.Env = e.env
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func gid(tn *itTenant) string { return strings.TrimPrefix(tn.drive, "group:") }

// accept sends the invitation through the web server, as the person opening the link.
func (e *itEnv) accept(token, password string) (int, map[string]any, *itUser) {
	p := &itUser{e: e, client: noRedirectClient()}
	code, out := p.post("/api/invite/accept", map[string]string{"token": token, "password": password})
	return code, out, p
}

func (e *itEnv) peek(token string) (int, map[string]any) {
	p := &itUser{e: e, client: noRedirectClient()}
	return p.post("/api/invite/peek", map[string]string{"token": token})
}

func canLogin(e *itEnv, email, pw string) bool {
	raw, _ := json.Marshal(map[string]string{"email": email, "password": pw})
	resp, err := http.Post(e.bknURL+"/v1/auth/login", "application/json", bytes.NewReader(raw))
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == 200
}

func TestInviteLifecycle(t *testing.T) {
	e := newITEnv(t)
	a, b := e.tenant("ta"), e.tenant("tb")
	adminTokenFile(t, e)

	code, inv := e.operator(map[string]any{"op": "create", "email": "New1@Example.test", "group": gid(a), "role": "member", "days": 7})
	if code != 200 || inv["ok"] != true {
		t.Fatalf("create: %d %v", code, inv)
	}
	token, _ := inv["token"].(string)
	if len(token) != 48 || inv["email"] != "new1@example.test" {
		t.Fatalf("a 192-bit token and a normalised email expected: %v", inv)
	}

	// the token is not stored anywhere: listing shows hashes' ids only
	_, list := e.operator(map[string]any{"op": "list"})
	if strings.Contains(toJSON(list), token) {
		t.Error("the invitation token appears in what bkn stores")
	}

	// the page greets only the holder of the link
	if code, out := e.peek(token); code != 200 || out["email"] != "new1@example.test" {
		t.Errorf("peek: %d %v", code, out)
	}
	if code, out := e.peek(strings.Repeat("a", 48)); code != 404 || out["ok"] != false {
		t.Errorf("an unknown token must be a generic 404: %d %v", code, out)
	}
	// the account exists but nobody can sign in to it yet
	if canLogin(e, "new1@example.test", "") || canLogin(e, "new1@example.test", "password") {
		t.Error("an unaccepted invitation must not be usable")
	}

	// the password policy is enforced INSIDE bkn, from the shared instance policy
	if code, out, _ := e.accept(token, "short"); code != 400 || errType(out) != "weak_password" {
		t.Errorf("too short: %d %v", code, out)
	}
	if err := writeConfig(driveConfig{PasswordMin: 12}); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := e.accept(token, "tenchars!!!"); code != 400 || !strings.Contains(toJSON(out), "12") {
		t.Errorf("the instance minimum of 12 must apply: %d %v", code, out)
	}
	if code, _ := e.peek(token); code != 200 {
		t.Error("a refused password must not burn the invitation")
	}

	code, out, person := e.accept(token, "a-chosen-password-1")
	if code != 200 || out["signed_in"] != true {
		t.Fatalf("accept: %d %v", code, out)
	}
	if !meSignedIn(person) {
		t.Fatal("accepting must leave the person signed in")
	}
	if code, body := person.drive(map[string]any{"op": "ls", "drive": a.drive, "path": "/"}); refused(code, body) {
		t.Errorf("the new member cannot see the group they were invited to: %d %v", code, body)
	}
	if code, body := person.drive(map[string]any{"op": "ls", "drive": b.drive, "path": "/"}); !refused(code, body) {
		t.Error("the new member can see ANOTHER tenant's drive")
	}
	if !canLogin(e, "new1@example.test", "a-chosen-password-1") {
		t.Error("the chosen password does not work")
	}

	// single use, and used links look like any other dead link
	if code, _, _ := e.accept(token, "another-password-22"); code != 404 {
		t.Errorf("a used invitation must not work again: %d", code)
	}
	if code, _ := e.peek(token); code != 404 {
		t.Errorf("a used invitation must not be peekable: %d", code)
	}
}

func TestInviteExpiryRevocationAndReissue(t *testing.T) {
	e := newITEnv(t)
	a := e.tenant("ta")

	// expires by itself
	_, inv := e.operator(map[string]any{"op": "create", "email": "soon@example.test", "group": gid(a), "days": 0.00002})
	tok := inv["token"].(string)
	time.Sleep(3200 * time.Millisecond) // timestamps have one-second resolution: wait out a whole extra second
	if code, _, _ := e.accept(tok, "long-enough-password"); code != 404 {
		t.Errorf("an expired invitation must be dead: %d", code)
	}

	// revoked: the link dies and the never-used account goes with it
	_, inv = e.operator(map[string]any{"op": "create", "email": "gone@example.test", "group": gid(a)})
	id, tok := inv["id"].(string), inv["token"].(string)
	if _, err := e.cliTry("auth", "user", "show", "gone@example.test"); err != nil {
		t.Fatal("the invited account should exist before revocation")
	}
	code, rev := e.operator(map[string]any{"op": "revoke", "id": id})
	if code != 200 || rev["account_removed"] != true {
		t.Fatalf("revoke: %d %v", code, rev)
	}
	if code, _, _ := e.accept(tok, "long-enough-password"); code != 404 {
		t.Errorf("a revoked invitation must be dead: %d", code)
	}
	if _, err := e.cliTry("auth", "user", "show", "gone@example.test"); err == nil {
		t.Error("an account that only existed for a revoked invitation must be removed")
	}
	if code, out := e.operator(map[string]any{"op": "revoke", "id": id}); code == 200 {
		t.Errorf("revoking twice should say it is already revoked: %v", out)
	}

	// re-issuing: only the newest link works
	_, first := e.operator(map[string]any{"op": "create", "email": "again@example.test", "group": gid(a)})
	_, second := e.operator(map[string]any{"op": "create", "email": "again@example.test", "group": gid(a)})
	if code, _, _ := e.accept(first["token"].(string), "long-enough-password"); code != 404 {
		t.Errorf("the replaced link must be dead: %d", code)
	}
	if code, _, _ := e.accept(second["token"].(string), "long-enough-password"); code != 200 {
		t.Errorf("the newest link must work: %d", code)
	}

	// an account that exists (and is in use) cannot be 'invited'
	if code, out := e.operator(map[string]any{"op": "create", "email": a.member.email, "group": gid(a)}); code == 200 || !strings.Contains(toJSON(out), "already has an account") {
		t.Errorf("inviting an existing account must be refused: %d %v", code, out)
	}
	// and used invitations cannot be revoked
	if code, out := e.operator(map[string]any{"op": "revoke", "id": second["id"]}); code == 200 || !strings.Contains(toJSON(out), "used") {
		t.Errorf("a used invitation cannot be revoked: %d %v", code, out)
	}
}

func TestInviteTokenIsSingleUseUnderRace(t *testing.T) {
	e := newITEnv(t)
	a := e.tenant("ta")
	_, inv := e.operator(map[string]any{"op": "create", "email": "race@example.test", "group": gid(a)})
	tok := inv["token"].(string)

	var wg sync.WaitGroup
	var mu sync.Mutex
	wins := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			code, _, _ := e.accept(tok, "long-enough-password-"+string(rune('a'+i)))
			if code == 200 {
				mu.Lock()
				wins++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if wins != 1 {
		t.Errorf("exactly one of 8 simultaneous uses may succeed, got %d", wins)
	}
}

func TestTenantAdminInvites(t *testing.T) {
	e := newITEnv(t)
	a, b := e.tenant("ta"), e.tenant("tb")
	adminTokenFile(t, e)
	// the service account's address has NO account here yet: the only thing that can refuse an
	// invitation for it is the service-account rule itself (an address that already has an
	// account is refused by another rule, which would hide this one)
	e.cli("", "kv", "set", "drive.service_email", "future-service@example.test")

	// a group owner invites into their own group, through the web API
	code, out := a.admin.post("/api/invites", map[string]any{"email": "guest1@example.test", "group": gid(a), "role": "reader"})
	if code != 200 || out["ok"] != true {
		t.Fatalf("a group owner must be able to invite: %d %v", code, out)
	}
	link, _ := out["link"].(string)
	if !strings.HasPrefix(link, e.web.URL+"/invite/") || !strings.HasSuffix(link, out["token"].(string)) {
		t.Errorf("the web API returns a full link: %q", link)
	}

	// and nobody else may
	for name, c := range map[string]struct {
		who   *itUser
		input map[string]any
	}{
		"a member (not an owner)":        {a.member, map[string]any{"email": "x1@example.test", "group": gid(a)}},
		"a reader":                       {a.read, map[string]any{"email": "x2@example.test", "group": gid(a)}},
		"an owner of ANOTHER tenant":     {b.admin, map[string]any{"email": "x3@example.test", "group": gid(a)}},
		"a group that does not exist":    {a.admin, map[string]any{"email": "x4@example.test", "group": "no-such-group"}},
		"no group at all":                {a.admin, map[string]any{"email": "x5@example.test"}},
		"the events service account":     {a.admin, map[string]any{"email": "Future-Service@Example.test", "group": gid(a)}},
		"an address that already exists": {a.admin, map[string]any{"email": b.admin.email, "group": gid(a)}},
		"a bad role":                     {a.admin, map[string]any{"email": "x6@example.test", "group": gid(a), "role": "superuser"}},
		"a bad address":                  {a.admin, map[string]any{"email": "not-an-email", "group": gid(a)}},
	} {
		if code, out := c.who.post("/api/invites", c.input); code == 200 {
			t.Errorf("%s was allowed to invite: %v", name, out)
		}
	}
	// a tenant admin can never issue a password reset: that would be an account takeover
	tok, _ := e.bknLogin(a.admin.email, a.admin.pw)
	if code, out := e.scriptAs(tok, "drive-invite", map[string]any{"op": "create", "reset": true, "email": a.member.email, "group": gid(a)}); code == 200 {
		t.Errorf("a group owner issued a password reset for a member: %v", out)
	}
	if code, out := a.admin.post("/api/invites", map[string]any{"email": a.member.email, "reset": true, "group": gid(a)}); code == 200 {
		t.Errorf("the web API let a reset through: %v", out)
	}

	// one tenant cannot take over another tenant's pending invitation
	if code, _ := b.admin.post("/api/invites", map[string]any{"email": "shared@example.test", "group": gid(b)}); code != 200 {
		t.Fatal("setup: B's invitation")
	}
	if code, out := a.admin.post("/api/invites", map[string]any{"email": "shared@example.test", "group": gid(a)}); code == 200 {
		t.Errorf("tenant A replaced tenant B's pending invitation: %v", out)
	}

	// visibility: each tenant sees only its own invitations
	_, la := a.admin.get("/api/invites")
	_, lb := b.admin.get("/api/invites")
	if !strings.Contains(la, "guest1@example.test") || strings.Contains(la, "shared@example.test") {
		t.Errorf("A's list: %s", la)
	}
	if !strings.Contains(lb, "shared@example.test") || strings.Contains(lb, "guest1@example.test") {
		t.Errorf("B's list: %s", lb)
	}
	if _, lm := a.member.get("/api/invites"); strings.Contains(lm, "guest1@example.test") {
		t.Errorf("a plain member can see invitations: %s", lm)
	}
	_, all := e.operator(map[string]any{"op": "list"})
	if !strings.Contains(toJSON(all), "guest1@example.test") || !strings.Contains(toJSON(all), "shared@example.test") {
		t.Errorf("the operator sees every invitation: %v", all)
	}

	// revoking: only the owner of that group
	var guestID string
	for _, row := range all["invites"].([]any) {
		if r := row.(map[string]any); r["email"] == "guest1@example.test" {
			guestID = r["id"].(string)
		}
	}
	if code, _ := b.admin.post("/api/invites/revoke", map[string]any{"id": guestID}); code == 200 {
		t.Error("another tenant revoked this tenant's invitation")
	}
	if code, out := a.admin.post("/api/invites/revoke", map[string]any{"id": guestID}); code != 200 {
		t.Errorf("the owner must be able to revoke: %d %v", code, out)
	}
}

func TestPasswordResetInvites(t *testing.T) {
	e := newITEnv(t)
	a := e.tenant("ta")
	adminTokenFile(t, e)
	svc := e.newAccount("events-service@example.test")
	e.cli(svc.email, "kv", "set", "drive.service_email", svc.email)

	if code, out := e.operator(map[string]any{"op": "create", "reset": true, "email": svc.email}); code == 200 {
		t.Errorf("the service account must never be reset: %v", out)
	}
	if code, out := e.operator(map[string]any{"op": "create", "reset": true, "email": "nobody@example.test"}); code == 200 {
		t.Errorf("a reset needs an existing account: %v", out)
	}

	old := a.member.pw
	code, inv := e.operator(map[string]any{"op": "create", "reset": true, "email": a.member.email})
	if code != 200 || inv["kind"] != "reset" {
		t.Fatalf("reset: %d %v", code, inv)
	}
	if !canLogin(e, a.member.email, old) {
		t.Error("issuing a reset must not change anything until it is used")
	}
	if !meSignedIn(a.member) {
		t.Fatal("setup")
	}
	if code, out, _ := e.accept(inv["token"].(string), "a-brand-new-password"); code != 200 {
		t.Fatalf("accept reset: %d %v", code, out)
	}
	if canLogin(e, a.member.email, old) {
		t.Error("the old password must be dead after a reset")
	}
	if !canLogin(e, a.member.email, "a-brand-new-password") {
		t.Error("the new password must work")
	}
	// bkn ended every session of the account: the old browser lapses at its next refresh
	_, s := a.member.session()
	if _, err := bkn.Refresh(s.Refresh); err == nil {
		t.Error("a reset must end the account's existing sessions")
	}
}

func TestInvitePageLeaksNothing(t *testing.T) {
	e := newITEnv(t)
	a := e.tenant("ta")
	_, inv := e.operator(map[string]any{"op": "create", "email": "page@example.test", "group": gid(a)})
	tok := inv["token"].(string)

	for _, path := range []string{"/invite/" + tok, "/invite/" + strings.Repeat("z", 48)} {
		resp, err := http.Get(e.web.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Errorf("%s: the page itself is the same for any token: %d", path, resp.StatusCode)
		}
		if strings.Contains(string(body), "page@example.test") || strings.Contains(string(body), tok) {
			t.Error("the page's HTML must not contain the email or the token")
		}
		if resp.Header.Get("Cache-Control") != "no-store" || resp.Header.Get("Referrer-Policy") != "no-referrer" {
			t.Errorf("an address that carries a credential must not be cached or leaked: %v", resp.Header)
		}
	}
}

// Defence in depth: even an invitation that already exists must not work for the service
// account if that address is later marked as the service account.
func TestInviteHookRefusesTheServiceAccountToo(t *testing.T) {
	e := newITEnv(t)
	a := e.tenant("ta")
	_, inv := e.operator(map[string]any{"op": "create", "email": "late-service@example.test", "group": gid(a)})
	e.cli("late-service@example.test", "kv", "set", "drive.service_email", "late-service@example.test")
	tok := inv["token"].(string)
	if code, _ := e.peek(tok); code != 404 {
		t.Errorf("peek for the service account: %d", code)
	}
	if code, _, _ := e.accept(tok, "long-enough-password"); code != 404 {
		t.Errorf("the service account must not get a password through an invitation: %d", code)
	}
}

// Revoking a RESET invitation must leave the real account alone: only an account that exists
// purely because of an unaccepted invitation may be removed with it.
func TestRevokingAResetNeverDeletesTheAccount(t *testing.T) {
	e := newITEnv(t)
	a := e.tenant("ta")
	_, inv := e.operator(map[string]any{"op": "create", "reset": true, "email": a.member.email})
	code, rev := e.operator(map[string]any{"op": "revoke", "id": inv["id"]})
	if code != 200 || rev["account_removed"] != false {
		t.Fatalf("revoke a reset: %d %v", code, rev)
	}
	if !canLogin(e, a.member.email, a.member.pw) {
		t.Fatal("revoking a reset deleted or broke a real, in-use account")
	}
	if code, _, _ := e.accept(inv["token"].(string), "long-enough-password"); code != 404 {
		t.Errorf("a revoked reset must be dead: %d", code)
	}
}
