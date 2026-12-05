package main

import (
	"bytes"
	"encoding/base64"
	"net/http"
	"strings"
	"testing"
)

// The isolation matrix: what one tenant must never be able to do to another, and
// what the roles inside a tenant allow. Each assertion names the user, the
// operation and the drive, so a failure says which guard broke.

const secretText = "tenant-b-secret-contents"

// seed puts one file in each tenant's group drive.
func seed(t *testing.T, a, b *itTenant) {
	t.Helper()
	if c := b.admin.upload(b.drive, "/", "secret.txt", []byte(secretText)); c != 200 {
		t.Fatalf("seeding tenant B: %d", c)
	}
	if c := a.admin.upload(a.drive, "/", "a.txt", []byte("tenant-a-file")); c != 200 {
		t.Fatalf("seeding tenant A: %d", c)
	}
}

func TestIsolationBetweenTenants(t *testing.T) {
	e := newITEnv(t)
	a, b := e.tenant("ta"), e.tenant("tb")
	seed(t, a, b)

	// every operation tenant A's people can try on tenant B's group drive
	ops := []map[string]any{
		{"op": "ls", "path": "/"},
		{"op": "stat", "path": "/secret.txt"},
		{"op": "download", "path": "/secret.txt"},
		{"op": "mkdir", "path": "/", "name": "intruder"},
		{"op": "rm", "path": "/secret.txt"},
		{"op": "mv", "path": "/secret.txt", "to": "/stolen.txt"},
		{"op": "quota"},
		{"op": "bin"},
		{"op": "empty-bin"},
		{"op": "share", "path": "/secret.txt", "user": "ta-member@example.test"},
		{"op": "shares", "path": "/secret.txt"},
		{"op": "link-create", "path": "/secret.txt"},
		{"op": "links"},
	}
	for who, u := range map[string]*itUser{"A admin": a.admin, "A member": a.member, "A reader": a.read} {
		for _, op := range ops {
			in := map[string]any{"drive": b.drive}
			for k, v := range op {
				in[k] = v
			}
			code, body := u.drive(in)
			if !refused(code, body) {
				t.Errorf("%s ran %q on tenant B's drive and it was NOT refused: %d %v", who, op["op"], code, body)
			}
			if strings.Contains(strings.ToLower(toJSON(body)), "secret") {
				t.Errorf("%s: the refusal for %q leaks a file name: %v", who, op["op"], body)
			}
		}
		// the plain HTTP routes too
		if code, body := u.get("/api/download?drive=" + b.drive + "&path=/secret.txt"); code < 400 || strings.Contains(body, secretText) {
			t.Errorf("%s downloaded tenant B's file: %d", who, code)
		}
		if code, body := u.get("/api/preview?drive=" + b.drive + "&path=/secret.txt"); code < 400 || strings.Contains(body, secretText) {
			t.Errorf("%s previewed tenant B's file: %d", who, code)
		}
		if code := u.upload(b.drive, "/", "planted.txt", []byte("x")); code < 400 {
			t.Errorf("%s uploaded into tenant B's drive: %d", who, code)
		}
	}

	// ...and tenant B's drive is exactly as it was
	code, body := b.admin.drive(map[string]any{"op": "ls", "drive": b.drive, "path": "/"})
	mustOK(t, "B admin ls", code, body)
	if names := entryNames(body); len(names) != 1 || names[0] != "secret.txt" {
		t.Errorf("tenant B's drive changed after the barrage: %v", names)
	}
	if code, text := b.member.get("/api/download?drive=" + b.drive + "&path=/secret.txt"); code != 200 && code != 302 && !strings.Contains(text, secretText) {
		// the download is a redirect to a signed URL; following it is covered by the next check
		t.Errorf("tenant B's own member cannot read their file: %d", code)
	}

	// listing groups never reveals another tenant's group
	for who, u := range map[string]*itUser{"A admin": a.admin, "A member": a.member, "A reader": a.read} {
		code, body := u.drive(map[string]any{"op": "groups"})
		mustOK(t, who+" groups", code, body)
		if s := toJSON(body); strings.Contains(s, b.drive) || strings.Contains(s, `"tb"`) {
			t.Errorf("%s can see tenant B's group: %s", who, s)
		}
	}
}

func TestRolesInsideATenant(t *testing.T) {
	e := newITEnv(t)
	a := e.tenant("ta")
	seed(t, a, e.tenant("tb"))

	// reader: can look, cannot change anything
	code, body := a.read.drive(map[string]any{"op": "ls", "drive": a.drive, "path": "/"})
	mustOK(t, "reader ls", code, body)
	for _, op := range []map[string]any{
		{"op": "mkdir", "path": "/", "name": "nope"},
		{"op": "rm", "path": "/a.txt"},
		{"op": "mv", "path": "/a.txt", "to": "/b.txt"},
		{"op": "link-create", "path": "/a.txt"},
	} {
		op["drive"] = a.drive
		if code, body := a.read.drive(op); !refused(code, body) {
			t.Errorf("a reader ran %q in their own tenant: %d %v", op["op"], code, body)
		}
	}
	if code := a.read.upload(a.drive, "/", "nope.txt", []byte("x")); code < 400 {
		t.Errorf("a reader uploaded: %d", code)
	}

	// member: can read and write
	code, body = a.member.drive(map[string]any{"op": "mkdir", "drive": a.drive, "path": "/", "name": "docs"})
	mustOK(t, "member mkdir", code, body)
	if code := a.member.upload(a.drive, "/docs", "m.txt", []byte("member file")); code != 200 {
		t.Errorf("a member could not upload: %d", code)
	}
	code, body = a.member.drive(map[string]any{"op": "ls", "drive": a.drive, "path": "/docs"})
	mustOK(t, "member ls", code, body)
	if names := entryNames(body); len(names) != 1 || names[0] != "m.txt" {
		t.Errorf("member's upload not listed: %v", names)
	}
}

func TestPersonalDrivesArePrivate(t *testing.T) {
	e := newITEnv(t)
	a, b := e.tenant("ta"), e.tenant("tb")
	// B's admin has a private file
	if c := b.admin.upload("user:me", "/", "diary.txt", []byte("private")); c != 200 {
		t.Fatalf("seeding a personal drive: %d", c)
	}
	for who, u := range map[string]*itUser{"A admin": a.admin, "A member": a.member, "B member": b.member} {
		for _, d := range []string{"user:" + b.admin.id} {
			for _, op := range []string{"ls", "stat", "quota", "bin"} {
				code, body := u.drive(map[string]any{"op": op, "drive": d, "path": "/diary.txt"})
				if !refused(code, body) {
					t.Errorf("%s ran %q on another person's personal drive: %d %v", who, op, code, body)
				}
			}
		}
	}
	if code, body := b.admin.drive(map[string]any{"op": "ls", "drive": "user:me", "path": "/"}); refused(code, body) {
		t.Errorf("the owner cannot list their own drive: %d %v", code, body)
	}
}

func TestSignInGuards(t *testing.T) {
	e := newITEnv(t)
	a := e.tenant("ta")

	// no session, no drive
	anon := &itUser{e: e, client: &http.Client{}}
	raw := bytes.NewReader([]byte(`{"op":"ls","drive":"user:me","path":"/"}`))
	req, _ := http.NewRequest("POST", e.web.URL+"/api/drive", raw)
	req.Header.Set("Content-Type", "application/json")
	if code, _ := anon.do(req); code != 401 {
		t.Errorf("an anonymous drive call must be a 401, got %d", code)
	}

	// the events service account never signs in with a password, even the right one
	svc := e.newAccount("events-service@example.test")
	t.Setenv("BKN_DRIVE_EVENT_EMAIL", svc.email)
	body := `{"email":"` + svc.email + `","password":"` + svc.pw + `"}`
	resp, err := http.Post(e.web.URL+"/api/login", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Errorf("the service account signed in with its password: %d", resp.StatusCode)
	}

	// sign-in by link: off unless asked for
	creds := base64.RawURLEncoding.EncodeToString([]byte(a.member.email + ":" + a.member.pw))
	jar := &itUser{e: e, client: noRedirectClient()}
	if code, _ := jar.get("/?c=" + creds); code == 302 && meSignedIn(jar) {
		t.Error("link sign-in worked although BKN_DRIVE_URL_LOGIN is off")
	}
	t.Setenv("BKN_DRIVE_URL_LOGIN", "1") // the positive control: the same link works once enabled
	on := &itUser{e: e, client: noRedirectClient()}
	on.get("/?c=" + creds)
	if !meSignedIn(on) {
		t.Error("link sign-in did not work when enabled: the guard above proves nothing")
	}
	t.Setenv("BKN_DRIVE_URL_LOGIN", "1")
	bad := &itUser{e: e, client: noRedirectClient()}
	bad.get("/?c=" + base64.RawURLEncoding.EncodeToString([]byte(a.member.email+":wrong")))
	if meSignedIn(bad) {
		t.Error("link sign-in accepted a wrong password")
	}
}

func TestEventsAdminAPIRequiresTheAllowlist(t *testing.T) {
	e := newITEnv(t)
	a := e.tenant("ta")
	t.Setenv("BKN_DRIVE_EVENT_ADMINS", a.admin.email)

	if code, _ := a.admin.get("/api/events"); code != 200 {
		t.Errorf("a listed admin must be allowed: %d", code)
	}
	for who, u := range map[string]*itUser{"member": a.member, "reader": a.read} {
		if code, _ := u.get("/api/events"); code != 403 {
			t.Errorf("a %s must not manage events: %d", who, code)
		}
	}
	anon := &itUser{e: e, client: &http.Client{}}
	req, _ := http.NewRequest("GET", e.web.URL+"/api/events", nil)
	if code, _ := anon.do(req); code != 401 {
		t.Errorf("anonymous: %d", code)
	}
}

func noRedirectClient() *http.Client {
	jar, _ := newJar()
	return &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func meSignedIn(u *itUser) bool {
	_, body := u.get("/api/me")
	return strings.Contains(strings.ReplaceAll(body, " ", ""), `"signed_in":true`)
}

func toJSON(v any) string {
	var b bytes.Buffer
	enc := jsonEncoder(&b)
	_ = enc.Encode(v)
	return b.String()
}
