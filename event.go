package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Event galleries: a public, login-free page where the people at an event can
// view, upload and (optionally) delete photos and videos.
//
//	https://drive.example.org/e/spring-fair
//
// The visitor has no account. This process signs in ONCE as a service account
// (the drive owner) and acts on its behalf, but only inside one folder per
// event and only through the four operations below -- the visitor never gets
// a token, a drive path, or any other drive op. The owner still sees (and can
// restore from the bin) everything in the normal drive UI.
//
// Config lives in events.json next to the sessions file and is re-read when it
// changes, so `bkn-drive event ...` needs no restart.

var (
	slugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,60}$`)

	// What may be uploaded. An open upload link on the internet gets abused;
	// restricting to photo/video extensions is the cheap, effective half of
	// the defence (the other half is the rate limit and the drive quota).
	mediaTypes = map[string]string{
		".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png",
		".gif": "image/gif", ".webp": "image/webp", ".avif": "image/avif",
		".heic": "image/heic", ".heif": "image/heif", ".bmp": "image/bmp",
		".mp4": "video/mp4", ".m4v": "video/mp4", ".mov": "video/quicktime",
		".webm": "video/webm", ".3gp": "video/3gpp", ".mkv": "video/x-matroska",
	}

	uploadByIP = newLimiter(300, time.Hour)
	unlockByIP = newLimiter(10, 10*time.Minute)
)

// Event is one shared gallery.
type Event struct {
	Slug     string `json:"slug"`
	Title    string `json:"title"`
	View     bool   `json:"view"`                     // visitors can see the gallery
	Upload   bool   `json:"upload"`                   // visitors can add files
	Delete   string `json:"delete"`                   // "none" | "own" | "any"
	Confirm  int    `json:"delete_confirm,omitempty"` // confirmations before a delete: 1 or 2 (default 2)
	Status   string `json:"status,omitempty"`         // "" or "open" | "closed" (view-only) | "archived" (link off, files kept)
	ClosesAt string `json:"closes_at,omitempty"`      // YYYY-MM-DD: view-only from the start of that day (UTC)
	Owner    string `json:"owner,omitempty"`          // who created it, for when several people manage events
	Lang     string `json:"lang,omitempty"`           // default page language: "fr" (default) | "en"
	PwSalt   string `json:"pw_salt,omitempty"`
	PwHash   string `json:"pw_hash,omitempty"` // empty = no password
	Created  string `json:"created"`
	ensured  bool
	ensureMu sync.Mutex
}

func (e *Event) folder() string { return "/events/" + e.Slug }

// state is what the event is RIGHT NOW: an explicit status, or open turned
// closed by its closing date. Public routes act on this, never on the raw fields.
func (e *Event) state() string {
	switch e.Status {
	case "archived":
		return "archived"
	case "closed":
		return "closed"
	}
	if e.ClosesAt != "" {
		if t, err := time.Parse("2006-01-02", e.ClosesAt); err == nil && !time.Now().UTC().Before(t) {
			return "closed"
		}
	}
	return "open"
}

// uploadsOpen and deleteMode are the settings after the state is applied: a
// closed event takes no more files and loses nothing.
func (e *Event) uploadsOpen() bool { return e.Upload && e.state() == "open" }
func (e *Event) deleteMode() string {
	if e.state() != "open" {
		return "none"
	}
	return e.Delete
}

// eventStore is the config file plus the small amount of per-event state.
type eventStore struct {
	mu     sync.Mutex
	path   string
	mtime  time.Time
	events map[string]*Event
	secret []byte
	owners map[string]map[string]string // slug -> file name -> uploader id
}

var evStore *eventStore

func eventsDir() string { return filepath.Dir(statePath()) }

func newEventStore() *eventStore {
	s := &eventStore{
		path:   envOr("BKN_DRIVE_EVENTS_FILE", filepath.Join(eventsDir(), "events.json")),
		events: map[string]*Event{},
		owners: map[string]map[string]string{},
	}
	s.secret = s.loadSecret()
	return s
}

// loadSecret keeps the cookie-signing key across restarts, so a deploy does
// not make every visitor re-enter an event password.
func (s *eventStore) loadSecret() []byte {
	p := filepath.Join(eventsDir(), "events.secret")
	if raw, err := os.ReadFile(p); err == nil && len(raw) >= 32 {
		return raw
	}
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	_ = os.WriteFile(p, key, 0o600)
	return key
}

// reload re-reads events.json when it changed on disk.
func (s *eventStore) reload() {
	info, err := os.Stat(s.path)
	if err != nil {
		return
	}
	if info.ModTime().Equal(s.mtime) {
		return
	}
	raw, err := os.ReadFile(s.path)
	if err != nil {
		return
	}
	var list []*Event
	if json.Unmarshal(raw, &list) != nil {
		return
	}
	next := map[string]*Event{}
	for _, e := range list {
		if old, ok := s.events[e.Slug]; ok {
			e.ensured = old.ensured // do not re-create the folder on every edit
		}
		next[e.Slug] = e
	}
	s.events, s.mtime = next, info.ModTime()
}

func (s *eventStore) get(slug string) *Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reload()
	return s.events[slug]
}

func (s *eventStore) all() []*Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reload()
	out := make([]*Event, 0, len(s.events))
	for _, e := range s.events {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Slug < out[j].Slug })
	return out
}

// mutate edits the event list under the lock and saves it. The CLI edits the same
// file, so it re-reads first, and re-reads after so this process sees its own write.
func (s *eventStore) mutate(fn func(list []*Event) ([]*Event, error)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reload()
	list := make([]*Event, 0, len(s.events))
	for _, e := range s.events {
		list = append(list, e)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Slug < list[j].Slug })
	out, err := fn(list)
	if err != nil {
		return err
	}
	if err := s.save(out); err != nil {
		return err
	}
	s.mtime = time.Time{} // force the next reload to pick the new file up
	s.reload()
	return nil
}

// setPassword stores a salted hash; an empty password clears it.
func (e *Event) setPassword(pw string) {
	if pw == "" {
		e.PwSalt, e.PwHash = "", ""
		return
	}
	salt := make([]byte, 8)
	_, _ = rand.Read(salt)
	e.PwSalt = hex.EncodeToString(salt)
	e.PwHash = hashPw(e.PwSalt, pw)
}

func (s *eventStore) save(list []*Event) error {
	raw, _ := json.MarshalIndent(list, "", "  ")
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// --- passwords and cookies --------------------------------------------------

func hashPw(salt, pw string) string {
	m := hmac.New(sha256.New, []byte(salt))
	m.Write([]byte(pw))
	return hex.EncodeToString(m.Sum(nil))
}

func (s *eventStore) unlockToken(e *Event) string {
	m := hmac.New(sha256.New, s.secret)
	m.Write([]byte("unlock|" + e.Slug + "|" + e.PwHash))
	return hex.EncodeToString(m.Sum(nil))
}

func (s *eventStore) unlocked(r *http.Request, e *Event) bool {
	if e.PwHash == "" {
		return true
	}
	c, err := r.Cookie("ev_" + e.Slug)
	return err == nil && subtle.ConstantTimeCompare([]byte(c.Value), []byte(s.unlockToken(e))) == 1
}

func setCookie(w http.ResponseWriter, r *http.Request, name, value string, days int) {
	http.SetCookie(w, &http.Cookie{
		Name: name, Value: value, Path: "/e/", MaxAge: days * 86400,
		HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: r.Header.Get("X-Forwarded-Proto") == "https",
	})
}

// visitorID is a random id in a cookie, used only to let "own" deletion work.
// It is not authentication: clearing cookies loses the right to delete.
func visitorID(w http.ResponseWriter, r *http.Request) string {
	if c, err := r.Cookie("ev_uid"); err == nil && len(c.Value) >= 16 {
		return c.Value
	}
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	id := hex.EncodeToString(b)
	setCookie(w, r, "ev_uid", id, 365)
	return id
}

// --- owners (who uploaded what) ---------------------------------------------

func (s *eventStore) ownersFile(slug string) string {
	return filepath.Join(eventsDir(), "events-"+slug+".owners.json")
}

func (s *eventStore) ownerMap(slug string) map[string]string {
	m, ok := s.owners[slug]
	if ok {
		return m
	}
	m = map[string]string{}
	if raw, err := os.ReadFile(s.ownersFile(slug)); err == nil {
		_ = json.Unmarshal(raw, &m)
	}
	s.owners[slug] = m
	return m
}

func (s *eventStore) setOwner(slug, name, uid string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.ownerMap(slug)
	m[name] = uid
	raw, _ := json.Marshal(m)
	_ = os.WriteFile(s.ownersFile(slug), raw, 0o600)
}

func (s *eventStore) ownerOf(slug, name string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ownerMap(slug)[name]
}

// --- service account --------------------------------------------------------

// svcAccount is the drive owner this process acts as for public events.
type svcAccount struct {
	mu       sync.Mutex
	email    string
	password string
	access   string
	at       time.Time
	// adminToken is bkn's static admin token, held ONLY to stream large files
	// to bkn's raw upload endpoint (the one route that avoids base64-in-JSON).
	// Empty means "use the drive-upload hook", which is capped by RAM.
	adminToken string
}

var svc *svcAccount

func loadSvc() (*svcAccount, string) {
	email := os.Getenv("BKN_DRIVE_EVENT_EMAIL")
	if email == "" {
		return nil, "BKN_DRIVE_EVENT_EMAIL is not set"
	}
	pwFile := os.Getenv("BKN_DRIVE_EVENT_PASSWORD_FILE")
	raw, err := os.ReadFile(pwFile)
	if err != nil {
		return nil, "BKN_DRIVE_EVENT_PASSWORD_FILE unreadable: " + err.Error()
	}
	if info, err := os.Stat(pwFile); err == nil && info.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Sprintf("%s is mode %o; it must be 600", pwFile, info.Mode().Perm())
	}
	pw := strings.TrimRight(string(raw), "\r\n")
	if pw == "" {
		return nil, "event password file is empty"
	}
	a := &svcAccount{email: email, password: pw}
	// Optional. Same rules as the password file: 0600, never logged.
	if f := os.Getenv("BKN_DRIVE_EVENT_ADMIN_TOKEN_FILE"); f != "" {
		raw, err := os.ReadFile(f)
		if err != nil {
			return nil, "BKN_DRIVE_EVENT_ADMIN_TOKEN_FILE unreadable: " + err.Error()
		}
		if info, err := os.Stat(f); err == nil && info.Mode().Perm()&0o077 != 0 {
			return nil, fmt.Sprintf("%s is mode %o; it must be 600", f, info.Mode().Perm())
		}
		a.adminToken = strings.TrimSpace(string(raw))
	}
	return a, ""
}

// token returns a fresh access token. Access tokens live 15 minutes, so one
// older than 10 is replaced by a new login before use -- an upload is streamed
// and cannot be replayed after a 401, so expiry must be avoided, not handled.
func (a *svcAccount) token() (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.access != "" && time.Since(a.at) < 10*time.Minute {
		return a.access, nil
	}
	toks, _, err := bkn.Login(a.email, a.password)
	if err != nil {
		return "", err
	}
	a.access, a.at = toks.Access, time.Now()
	return a.access, nil
}

func (a *svcAccount) drive(input map[string]any) (json.RawMessage, error) {
	tok, err := a.token()
	if err != nil {
		return nil, err
	}
	input["drive"] = "user:me"
	return bkn.Drive(tok, input)
}

// ensureFolder creates /events/<slug> once. mkdir on an existing folder fails,
// so the errors are ignored and a listing is what proves the folder exists.
func (a *svcAccount) ensureFolder(e *Event) error {
	e.ensureMu.Lock()
	defer e.ensureMu.Unlock()
	if e.ensured {
		return nil
	}
	_, _ = a.drive(map[string]any{"op": "mkdir", "path": "/", "name": "events"})
	_, _ = a.drive(map[string]any{"op": "mkdir", "path": "/events", "name": e.Slug})
	if _, err := a.drive(map[string]any{"op": "ls", "path": e.folder(), "limit": 1}); err != nil {
		return err
	}
	e.ensured = true
	return nil
}

// uploadStream sends one file to the drive-upload hook without holding it in
// memory: the JSON body is built around a base64 encoder reading the file.
func (a *svcAccount) uploadStream(e *Event, name, ctype string, src io.Reader) (json.RawMessage, error) {
	tok, err := a.token()
	if err != nil {
		return nil, err
	}
	head, _ := json.Marshal(map[string]string{
		"drive": "user:me", "path": e.folder(), "name": name, "content_type": ctype,
	})
	prefix := append(bytes.TrimSuffix(head, []byte("}")), []byte(`,"content_base64":"`)...)

	pr, pw := io.Pipe()
	go func() {
		_, err := pw.Write(prefix)
		if err == nil {
			enc := base64.NewEncoder(base64.StdEncoding, pw)
			if _, err = io.Copy(enc, src); err == nil {
				err = enc.Close()
			}
		}
		if err == nil {
			_, err = pw.Write([]byte(`"}`))
		}
		pw.CloseWithError(err)
	}()

	req, _ := http.NewRequest(http.MethodPost, bkn.Base+"/v1/hooks/drive-upload", pr)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, err := bkn.HTTP.Do(req)
	if err != nil {
		pr.CloseWithError(err)
		return nil, &apiError{Status: 502, Type: "unreachable", Message: "the drive is unreachable: " + err.Error()}
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 400 {
		return nil, decodeErr(resp.StatusCode, out)
	}
	return out, nil
}

// --- naming -----------------------------------------------------------------

var unsafeName = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

// storedName makes a unique, filesystem-safe name that keeps the extension.
// Two phones both producing IMG_0001.jpg must not collide, so a random suffix
// is always added.
func storedName(original string) (name, ctype string, ok bool) {
	ext := strings.ToLower(filepath.Ext(original))
	ctype, ok = mediaTypes[ext]
	if !ok {
		return "", "", false
	}
	stem := strings.TrimSuffix(filepath.Base(original), filepath.Ext(original))
	stem = strings.Trim(unsafeName.ReplaceAllString(stem, "-"), "-.")
	if len(stem) > 40 {
		stem = stem[:40]
	}
	if stem == "" {
		stem = "photo"
	}
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	return fmt.Sprintf("%s-%s%s", stem, hex.EncodeToString(b), ext), ctype, true
}

func validStoredName(n string) bool {
	if n == "" || len(n) > 100 || strings.ContainsAny(n, "/\\") || strings.HasPrefix(n, ".") {
		return false
	}
	_, ok := mediaTypes[strings.ToLower(filepath.Ext(n))]
	return ok
}

func kindOf(ctype string) string {
	if strings.HasPrefix(ctype, "video/") {
		return "video"
	}
	return "image"
}

var errLocked = errors.New("locked")

// --- streaming upload (large files) -----------------------------------------

// subOf reads the account id out of an access token. The token is ours and
// came straight from bkn over a connection we dialled, so this only extracts a
// claim; nothing here authenticates anybody.
func subOf(access string) string {
	parts := strings.Split(access, ".")
	if len(parts) != 3 {
		return ""
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return ""
	}
	var claims struct {
		Sub string `json:"sub"`
	}
	_ = json.Unmarshal(raw, &claims)
	return claims.Sub
}

// bigUploads bounds how many files stream to disk at once, so a crowd of
// phones cannot saturate the disk or the uplink.
var bigUploads = make(chan struct{}, 3)

// uploadRaw streams the file to bkn's raw files endpoint, then registers it as
// a drive entry. Memory stays flat whatever the size: the bytes are copied
// through, never held. If registering fails, the drive-register script has
// already deleted the blob (and the delete below covers a lost response).
func (a *svcAccount) uploadRaw(ev *Event, name, ctype string, src io.Reader) (json.RawMessage, error) {
	tok, err := a.token()
	if err != nil {
		return nil, err
	}
	sub := subOf(tok)
	if sub == "" {
		return nil, &apiError{Status: 500, Type: "internal_error", Message: "cannot read the account id from the token"}
	}
	rnd := make([]byte, 12)
	_, _ = rand.Read(rnd)
	blob := "user-" + sub + "-" + hex.EncodeToString(rnd)

	req, _ := http.NewRequest(http.MethodPost, bkn.Base+"/v1/files/drive-blobs/"+blob, src)
	req.Header.Set("Authorization", "Bearer "+a.adminToken)
	req.Header.Set("Content-Type", ctype)
	resp, err := bkn.HTTP.Do(req)
	if err != nil {
		return nil, &apiError{Status: 502, Type: "unreachable", Message: "the drive is unreachable: " + err.Error()}
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, decodeErr(resp.StatusCode, body)
	}

	out, err := a.driveScript("drive-register", map[string]any{
		"path": ev.folder(), "name": name, "blob": blob, "content_type": ctype,
	})
	if err != nil {
		// The script cleans up after itself on a refusal; this is for the
		// case where its answer never arrived.
		del, _ := http.NewRequest(http.MethodDelete, bkn.Base+"/v1/files/drive-blobs/"+blob, nil)
		del.Header.Set("Authorization", "Bearer "+a.adminToken)
		if r, derr := bkn.HTTP.Do(del); derr == nil {
			r.Body.Close()
		}
		return nil, err
	}
	return out, nil
}

// driveScript runs a bkn script as the service account.
func (a *svcAccount) driveScript(script string, input map[string]any) (json.RawMessage, error) {
	tok, err := a.token()
	if err != nil {
		return nil, err
	}
	var res scriptResult
	if err := bkn.post("/v1/script/"+script+"/run", tok, input, &res); err != nil {
		var ae *apiError
		if errors.As(err, &ae) && ae.Status == http.StatusUnprocessableEntity {
			return nil, &apiError{Status: 422, Type: "drive_error", Message: ae.Message}
		}
		return nil, err
	}
	if res.Run.Status == "error" || !res.OK {
		return nil, &apiError{Status: 422, Type: "drive_error", Message: unwrapThrow(res.Run.Error)}
	}
	return res.Value, nil
}
