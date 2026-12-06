package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// The event management API behind the app's "Events" view.
//
//	GET  /api/events                 list, with each event's file count and size
//	POST /api/events                 create
//	POST /api/events/<slug>          change settings, password, state, closing date
//	POST /api/events/<slug>/delete   remove the event (optionally bin its files)
//
// Who may use it: the instance's superadmin (BKN_DRIVE_SUPERADMIN, a single email), and
// later the admins each organisation provisions in the database. Events record their owner,
// so widening canManage to an event's own organisation is a change in one place.

// isSuperadmin is the one operator of the instance. It is configuration, not data, so it
// cannot be granted by anything a tenant can do.
func isSuperadmin(email string) bool {
	s := strings.ToLower(strings.TrimSpace(os.Getenv("BKN_DRIVE_SUPERADMIN")))
	return s != "" && strings.ToLower(strings.TrimSpace(email)) == s
}

// canManage: the superadmin manages every event today.
func canManage(email string, _ *Event) bool { return isSuperadmin(email) }

// adminSession returns the signed-in superadmin's email, or answers the request.
//
// The session is a cookie, so a page on another site could make the browser send
// it. Changes therefore have to be JSON (which a cross-site form cannot send
// without a preflight this server never grants) and from our own origin.
func adminSession(w http.ResponseWriter, r *http.Request) (string, bool) {
	_, sess, err := sessions.get(r)
	if err != nil {
		writeAPIErr(w, err)
		return "", false
	}
	if !isSuperadmin(sess.Email) {
		writeAPIErr(w, &apiError{Status: 403, Type: "forbidden", Message: "you cannot manage events"})
		return "", false
	}
	if r.Method != http.MethodGet {
		if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			writeAPIErr(w, &apiError{Status: 415, Type: "validation_error", Message: "send JSON"})
			return "", false
		}
		if o := r.Header.Get("Origin"); o != "" {
			if u, err := url.Parse(o); err != nil || u.Host != r.Host {
				writeAPIErr(w, &apiError{Status: 403, Type: "forbidden", Message: "cross-site request refused"})
				return "", false
			}
		}
	}
	if ok, retry := apiByIP.allow(clientIP(r)); !ok {
		tooMany(w, retry, "too many requests")
		return "", false
	}
	return sess.Email, true
}

func handleEventsAPI(w http.ResponseWriter, r *http.Request) {
	email, ok := adminSession(w, r)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/events"), "/")
	slug, sub, _ := strings.Cut(rest, "/")
	switch {
	case slug == "" && r.Method == http.MethodGet:
		eventsList(w, email)
	case slug == "" && r.Method == http.MethodPost:
		eventsCreate(w, r, email)
	case slug != "" && sub == "" && r.Method == http.MethodPost:
		eventsUpdate(w, r, email, slug)
	case slug != "" && sub == "delete" && r.Method == http.MethodPost:
		eventsDelete(w, r, email, slug)
	default:
		http.NotFound(w, r)
	}
}

// folderStats counts an event's files; zero when the folder does not exist yet.
func folderStats(ev *Event) (files, bytes int64) {
	if svc == nil {
		return 0, 0
	}
	raw, err := svc.drive(map[string]any{"op": "ls", "path": ev.folder(), "limit": 5000})
	if err != nil {
		return 0, 0
	}
	var l struct {
		Entries []struct {
			Kind string `json:"kind"`
			Size int64  `json:"size"`
		} `json:"entries"`
	}
	if json.Unmarshal(raw, &l) != nil {
		return 0, 0
	}
	for _, e := range l.Entries {
		if e.Kind == "file" {
			files++
			bytes += e.Size
		}
	}
	return files, bytes
}

func adminEventJSON(ev *Event, files, bytes int64) map[string]any {
	status := ev.Status
	if status == "" {
		status = "open"
	}
	return map[string]any{
		"slug": ev.Slug, "title": ev.Title, "state": ev.state(), "status": status, "closes_at": ev.ClosesAt,
		"view": ev.View, "upload": ev.Upload, "delete": ev.Delete, "delete_confirm": deleteConfirms(ev),
		"lang": ev.Lang, "lang_effective": pageLang(ev), "has_password": ev.PwHash != "",
		"owner": ev.Owner, "created": ev.Created, "path": "/e/" + ev.Slug, "files": files, "bytes": bytes,
	}
}

func eventsList(w http.ResponseWriter, email string) {
	out := []map[string]any{}
	for _, ev := range evStore.all() {
		if !canManage(email, ev) {
			continue
		}
		f, b := folderStats(ev)
		out = append(out, adminEventJSON(ev, f, b))
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "events": out})
}

// eventBody is a create/update request. A nil field means "leave it alone".
type eventBody struct {
	Slug          *string `json:"slug"`
	Title         *string `json:"title"`
	View          *bool   `json:"view"`
	Upload        *bool   `json:"upload"`
	Delete        *string `json:"delete"`
	Confirm       *int    `json:"delete_confirm"`
	Lang          *string `json:"lang"`
	Password      *string `json:"password"`
	ClearPassword bool    `json:"clear_password"`
	ClosesAt      *string `json:"closes_at"`
	Status        *string `json:"status"`
}

func badInput(msg string) error {
	return &apiError{Status: 400, Type: "validation_error", Message: msg}
}

// apply validates and sets the fields present in the body.
func (b *eventBody) apply(ev *Event) error {
	if b.Title != nil {
		t := strings.TrimSpace(*b.Title)
		if len([]rune(t)) > 120 {
			return badInput("the title is limited to 120 characters")
		}
		if t == "" {
			t = ev.Slug
		}
		ev.Title = t
	}
	if b.View != nil {
		ev.View = *b.View
	}
	if b.Upload != nil {
		ev.Upload = *b.Upload
	}
	if b.Delete != nil {
		switch *b.Delete {
		case "none", "own", "any":
			ev.Delete = *b.Delete
		default:
			return badInput(`delete must be "none", "own" or "any"`)
		}
	}
	if b.Confirm != nil {
		if *b.Confirm != 1 && *b.Confirm != 2 {
			return badInput("delete_confirm must be 1 or 2")
		}
		ev.Confirm = *b.Confirm
	}
	if b.Lang != nil {
		if l := *b.Lang; l != "" && l != "fr" && l != "en" {
			return badInput(`lang must be "", "fr" or "en"`)
		}
		ev.Lang = *b.Lang
	}
	if b.Status != nil {
		switch *b.Status {
		case "open":
			ev.Status = ""
		case "closed", "archived":
			ev.Status = *b.Status
		default:
			return badInput(`status must be "open", "closed" or "archived"`)
		}
	}
	if b.ClosesAt != nil {
		if d := strings.TrimSpace(*b.ClosesAt); d != "" {
			if _, err := time.Parse("2006-01-02", d); err != nil {
				return badInput("closes_at must be a date like 2027-01-15")
			}
			ev.ClosesAt = d
		} else {
			ev.ClosesAt = ""
		}
	}
	switch {
	case b.ClearPassword:
		ev.setPassword("")
	case b.Password != nil && *b.Password != "":
		if len(*b.Password) < 4 {
			return badInput("a password needs at least 4 characters")
		}
		ev.setPassword(*b.Password)
	}
	return nil
}

func decodeEventBody(r *http.Request) (*eventBody, error) {
	var b eventBody
	if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&b); err != nil {
		return nil, badInput("body must be JSON")
	}
	return &b, nil
}

// freeSlugs suggests names that are not taken, for when two organisers want the
// same obvious name.
func freeSlugs(base string, taken func(string) bool) []string {
	if len(base) > 55 {
		base = base[:55]
	}
	var out []string
	for n := 2; n <= 20 && len(out) < 3; n++ {
		if c := fmt.Sprintf("%s-%d", base, n); !taken(c) {
			out = append(out, c)
		}
	}
	return out
}

func eventsCreate(w http.ResponseWriter, r *http.Request, email string) {
	b, err := decodeEventBody(r)
	if err != nil {
		writeAPIErr(w, err)
		return
	}
	slug := ""
	if b.Slug != nil {
		slug = strings.ToLower(strings.TrimSpace(*b.Slug))
	}
	if !slugRe.MatchString(slug) {
		writeAPIErr(w, badInput("the link name needs 2-61 characters: lowercase letters, digits and dashes (e.g. spring-fair-2027)"))
		return
	}
	ev := &Event{Slug: slug, Title: slug, View: true, Upload: true, Delete: "own", Owner: email,
		Created: time.Now().UTC().Format(time.RFC3339)}
	if err := b.apply(ev); err != nil {
		writeAPIErr(w, err)
		return
	}
	err = evStore.mutate(func(list []*Event) ([]*Event, error) {
		for _, e := range list {
			if e.Slug == slug {
				names := map[string]bool{}
				for _, x := range list {
					names[x.Slug] = true
				}
				return nil, &suggestErr{apiError{Status: 409, Type: "slug_taken",
					Message: fmt.Sprintf("the link name %q is already used", slug)},
					freeSlugs(slug, func(c string) bool { return names[c] })}
			}
		}
		return append(list, ev), nil
	})
	if err != nil {
		writeAPIErr(w, err)
		return
	}
	if svc != nil {
		if err := svc.ensureFolder(ev); err != nil {
			fmt.Fprintf(os.Stderr, "[events] folder for %s not ready yet: %v\n", slug, err)
		}
	}
	vigieTrack(r, "/e/"+slug, "event_created", "", map[string]any{"event": slug})
	writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "event": adminEventJSON(ev, 0, 0)})
}

// suggestErr is an apiError that also carries alternative names.
type suggestErr struct {
	apiError
	Suggestions []string
}

func eventsUpdate(w http.ResponseWriter, r *http.Request, email, slug string) {
	b, err := decodeEventBody(r)
	if err != nil {
		writeAPIErr(w, err)
		return
	}
	var updated *Event
	err = evStore.mutate(func(list []*Event) ([]*Event, error) {
		for _, e := range list {
			if e.Slug == slug {
				if !canManage(email, e) {
					return nil, &apiError{Status: 403, Type: "forbidden", Message: "you cannot manage this event"}
				}
				if err := b.apply(e); err != nil {
					return nil, err
				}
				updated = e
				return list, nil
			}
		}
		return nil, &apiError{Status: 404, Type: "not_found", Message: "no such event"}
	})
	if err != nil {
		writeAPIErr(w, err)
		return
	}
	vigieTrack(r, "/e/"+slug, "event_updated", "", map[string]any{"event": slug, "state": updated.state()})
	f, by := folderStats(updated)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "event": adminEventJSON(updated, f, by)})
}

func eventsDelete(w http.ResponseWriter, r *http.Request, email, slug string) {
	var body struct {
		Confirm string `json:"confirm"`
		Files   string `json:"files"` // "bin" moves the photos to the drive's bin; "keep" leaves them
	}
	if json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&body) != nil || body.Confirm != slug {
		writeAPIErr(w, badInput("type the event's link name to confirm"))
		return
	}
	var gone *Event
	err := evStore.mutate(func(list []*Event) ([]*Event, error) {
		out := make([]*Event, 0, len(list))
		for _, e := range list {
			if e.Slug != slug {
				out = append(out, e)
				continue
			}
			if !canManage(email, e) {
				return nil, &apiError{Status: 403, Type: "forbidden", Message: "you cannot manage this event"}
			}
			gone = e
		}
		if gone == nil {
			return nil, &apiError{Status: 404, Type: "not_found", Message: "no such event"}
		}
		return out, nil
	})
	if err != nil {
		writeAPIErr(w, err)
		return
	}
	binned := false
	if body.Files == "bin" && svc != nil {
		if _, err := svc.drive(map[string]any{"op": "rm", "path": gone.folder(), "confirm": true}); err == nil {
			binned = true
		} else {
			fmt.Fprintf(os.Stderr, "[events] %s removed but its files could not be binned: %v\n", slug, err)
		}
	}
	vigieTrack(r, "/e/"+slug, "event_deleted", "", map[string]any{"event": slug, "files_binned": binned})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "deleted": slug, "files_binned": binned})
}
