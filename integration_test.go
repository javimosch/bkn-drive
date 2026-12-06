package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Integration harness: a REAL bkn, the real bkn-drive routes, real users.
//
//	BKN_BIN=/path/to/bkn BKN_EXAMPLES=/path/to/bkn/examples/drive go test -run Isolation -v
//
// Without those variables the tests skip (see docs/testing.md). CI provides both.

type itEnv struct {
	t      *testing.T
	bin    string
	env    []string
	bknURL string
	admin  string
	web    *httptest.Server
	dir    string
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func freePort(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	_, port, _ := net.SplitHostPort(l.Addr().String())
	return port
}

func newITEnv(t *testing.T) *itEnv {
	t.Helper()
	bin, examples := os.Getenv("BKN_BIN"), os.Getenv("BKN_EXAMPLES")
	if bin == "" || examples == "" {
		t.Skip("set BKN_BIN and BKN_EXAMPLES to run the integration tests (see docs/testing.md)")
	}
	dir := t.TempDir()
	e := &itEnv{t: t, bin: bin, dir: dir, admin: randHex(24)}
	e.env = append(os.Environ(),
		"BKN_HOME="+dir+"/home", "BKN_DATA="+dir+"/home/bkn.db", "BKN_FILES_DIR="+dir+"/home/files",
		"BKN_ADMIN_TOKEN="+e.admin, "BKN_ENCRYPTION_KEY="+randHex(32), "BKN_AUTH_SECRET="+randHex(32),
		"BKN_SCRIPT_ALLOW_PRIVATE_NET=1") // the scripts talk to a local fake mail provider
	if err := os.MkdirAll(dir+"/home/files", 0o755); err != nil {
		t.Fatal(err)
	}

	port := freePort(t)
	var logs bytes.Buffer
	cmd := exec.Command(bin, "serve", "--host", "127.0.0.1", "--port", port)
	cmd.Env, cmd.Stdout, cmd.Stderr = e.env, &logs, &logs
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _, _ = cmd.Process.Wait() })
	e.bknURL = "http://127.0.0.1:" + port
	for i := 0; ; i++ {
		if resp, err := http.Get(e.bknURL + "/_health"); err == nil {
			resp.Body.Close()
			break
		}
		if i > 100 {
			t.Fatalf("bkn did not start:\n%s", logs.String())
		}
		time.Sleep(100 * time.Millisecond)
	}

	e.cli("", "files", "ns", "create", "drive-blobs", "--max-bytes", "52428800", "--signing-key", "auto")
	e.cli("", "script", "create", "drive", "--file", filepath.Join(examples, "drive.js"), "--run-access", "user")
	e.cli("", "script", "create", "drive-upload", "--file", filepath.Join(examples, "drive-upload.js"))
	e.cli("", "script", "create", "drive-link", "--file", filepath.Join(examples, "drive-link.js"))
	e.cli("", "script", "create", "drive-register", "--file", "bkn-scripts/drive-register.js", "--run-access", "user")
	e.cli("", "script", "create", "drive-invite", "--file", "bkn-scripts/drive-invite.js", "--run-access", "user", "--allow-net", "127.0.0.1", "--timeout", "20000")
	e.cli("", "script", "create", "drive-members", "--file", "bkn-scripts/drive-members.js", "--run-access", "user")
	e.cli("", "script", "create", "drive-tenant", "--file", "bkn-scripts/drive-tenant.js", "--run-access", "user") // widest access, so the script's own operator check is what is tested
	e.cli("", "script", "create", "drive-invite-hook", "--file", "bkn-scripts/drive-invite-hook.js", "--allow-net", "127.0.0.1", "--timeout", "20000")
	e.cli("", "hooks", "create", "drive-invite", "--script", "drive-invite-hook", "--max-bytes", "4096", "--rate-limit", "600")
	e.cli("", "hooks", "create", "drive-upload", "--script", "drive-upload", "--max-bytes", "20000000", "--rate-limit", "600")
	e.cli("", "hooks", "create", "drive-link", "--script", "drive-link", "--max-bytes", "4096", "--rate-limit", "600")
	e.adminRun(map[string]any{"op": "policy-set", "target": "global", "max_storage_bytes": 50 << 20, "max_upload_bytes": 5 << 20})

	// the real bkn-drive routes, in front of that bkn
	t.Setenv("BKN_URL", e.bknURL)
	t.Setenv("BKN_DRIVE_STATE", dir+"/sessions.json")
	for _, k := range []string{"BKN_DRIVE_URL_LOGIN", "BKN_DRIVE_EVENT_EMAIL", "BKN_DRIVE_SUPERADMIN", "BKN_DRIVE_AUTOLOGIN_EMAIL"} {
		t.Setenv(k, "")
	}
	loginByIP.reset()
	loginByAccount.reset()
	apiByIP.reset()
	passwordByAccount.reset()
	resetConfigCache()
	e.web = httptest.NewServer(buildMux())
	t.Cleanup(e.web.Close)
	return e
}

// cli runs the bkn command line against this instance's database.
func (e *itEnv) cli(stdin string, args ...string) string {
	e.t.Helper()
	cmd := exec.Command(e.bin, args...)
	cmd.Env = e.env
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		e.t.Fatalf("bkn %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

// adminRun runs a drive operation with the instance admin token.
func (e *itEnv) adminRun(input map[string]any) map[string]any {
	e.t.Helper()
	raw, _ := json.Marshal(input)
	req, _ := http.NewRequest("POST", e.bknURL+"/v1/script/drive/run", bytes.NewReader(raw))
	req.Header.Set("Authorization", "Bearer "+e.admin)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	body, _ := io.ReadAll(resp.Body)
	_ = json.Unmarshal(body, &out)
	if resp.StatusCode >= 300 {
		e.t.Fatalf("admin %v: %d %s", input["op"], resp.StatusCode, body)
	}
	return out
}

// bknLogin signs in to bkn directly: the access token and the user id.
func (e *itEnv) bknLogin(email, pw string) (token, id string) {
	e.t.Helper()
	raw, _ := json.Marshal(map[string]string{"email": email, "password": pw})
	resp, err := http.Post(e.bknURL+"/v1/auth/login", "application/json", bytes.NewReader(raw))
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out struct {
		Tokens struct {
			Access string `json:"access_token"`
			User   struct {
				ID string `json:"id"`
			} `json:"user"`
		} `json:"tokens"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	if out.Tokens.Access == "" {
		e.t.Fatalf("bkn login failed for %s (%d)", email, resp.StatusCode)
	}
	return out.Tokens.Access, out.Tokens.User.ID
}

// userRun runs a drive operation as that user, straight against bkn.
func (e *itEnv) userRun(token string, input map[string]any) map[string]any {
	e.t.Helper()
	raw, _ := json.Marshal(input)
	req, _ := http.NewRequest("POST", e.bknURL+"/v1/script/drive/run", bytes.NewReader(raw))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	body, _ := io.ReadAll(resp.Body)
	_ = json.Unmarshal(body, &out)
	if resp.StatusCode >= 300 {
		e.t.Fatalf("%v as a user: %d %s", input["op"], resp.StatusCode, body)
	}
	return out
}

// ---- people -----------------------------------------------------------------

type itUser struct {
	e      *itEnv
	email  string
	pw     string
	id     string
	client *http.Client
}

func (e *itEnv) newAccount(email string) *itUser {
	pw := "pw-" + randHex(8)
	e.cli(pw, "auth", "user", "create", email, "--password-stdin", "--name", email)
	_, id := e.bknLogin(email, pw)
	return &itUser{e: e, email: email, pw: pw, id: id}
}

// web signs in through bkn-drive's own login route and returns a client with the session.
func (u *itUser) web() *itUser {
	jar, _ := cookiejar.New(nil)
	u.client = &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	raw, _ := json.Marshal(map[string]any{"email": u.email, "password": u.pw})
	resp, err := u.client.Post(u.e.web.URL+"/api/login", "application/json", bytes.NewReader(raw))
	if err != nil {
		u.e.t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		u.e.t.Fatalf("web login for %s: %d", u.email, resp.StatusCode)
	}
	return u
}

func (u *itUser) do(req *http.Request) (int, string) {
	resp, err := u.client.Do(req)
	if err != nil {
		u.e.t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body)
}

// drive runs a drive operation through the real /api/drive route.
func (u *itUser) drive(input map[string]any) (int, map[string]any) {
	raw, _ := json.Marshal(input)
	req, _ := http.NewRequest("POST", u.e.web.URL+"/api/drive", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	code, body := u.do(req)
	var out map[string]any
	_ = json.Unmarshal([]byte(body), &out)
	return code, out
}

func (u *itUser) get(path string) (int, string) {
	req, _ := http.NewRequest("GET", u.e.web.URL+path, nil)
	return u.do(req)
}

func (u *itUser) upload(drive, path, name string, data []byte) int {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("drive", drive)
	_ = mw.WriteField("path", path)
	fw, _ := mw.CreateFormFile("file", name)
	_, _ = fw.Write(data)
	_ = mw.Close()
	req, _ := http.NewRequest("POST", u.e.web.URL+"/api/upload", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	code, _ := u.do(req)
	return code
}

// ---- tenants ----------------------------------------------------------------

type itTenant struct {
	slug                string
	drive               string // group:<id>
	admin, member, read *itUser
}

// tenant provisions an org with a group drive: an admin (org admin, group owner),
// a member (read/write) and a reader (read only).
func (e *itEnv) tenant(slug string) *itTenant {
	e.t.Helper()
	tn := &itTenant{slug: slug}
	tn.admin = e.newAccount(slug + "-admin@example.test")
	tn.member = e.newAccount(slug + "-member@example.test")
	tn.read = e.newAccount(slug + "-reader@example.test")
	e.cli("", "auth", "org", "create", slug, "--name", slug)
	e.cli("", "auth", "member", "add", slug, tn.admin.email, "--role", "admin")
	e.cli("", "auth", "member", "add", slug, tn.member.email, "--role", "member")
	e.cli("", "auth", "member", "add", slug, tn.read.email, "--role", "member")

	tok, _ := e.bknLogin(tn.admin.email, tn.admin.pw)
	out := e.userRun(tok, map[string]any{"op": "group-create", "name": slug, "org": slug})
	tn.drive, _ = out["value"].(map[string]any)["drive"].(string)
	gid := strings.TrimPrefix(tn.drive, "group:")
	e.userRun(tok, map[string]any{"op": "group-add", "group": gid, "user": tn.member.email, "role": "member"})
	e.userRun(tok, map[string]any{"op": "group-add", "group": gid, "user": tn.read.email, "role": "reader"})
	for _, u := range []*itUser{tn.admin, tn.member, tn.read} {
		u.web()
	}
	return tn
}

// refused is true when the request did not succeed: an HTTP error, or ok:false.
func refused(code int, body map[string]any) bool {
	if code >= 400 {
		return true
	}
	ok, _ := body["ok"].(bool)
	return !ok
}

func entryNames(body map[string]any) []string {
	v, _ := body["value"].(map[string]any)
	var out []string
	for _, e := range v["entries"].([]any) {
		out = append(out, e.(map[string]any)["name"].(string))
	}
	return out
}

func mustOK(t *testing.T, what string, code int, body map[string]any) {
	t.Helper()
	if refused(code, body) {
		t.Fatalf("%s should succeed: %d %v", what, code, body)
	}
}

var _ = fmt.Sprintf

func newJar() (*cookiejar.Jar, error) { return cookiejar.New(nil) }

func jsonEncoder(w io.Writer) *json.Encoder { return json.NewEncoder(w) }
