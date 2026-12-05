package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// MaxEventUpload is the biggest single photo or video a visitor may send.
// Videos are why it is larger than the 25MB the signed-in UI allows; set it
// to match the drive-upload hook's --max-bytes. bkn needs ~27x the file size in RAM
// while it ingests one (measured: 100MB -> 2.8GB), so raise it with care.
var MaxEventUpload = int64(60) << 20

// registerEvents wires the public routes. Without a service account the
// feature is off and says why, rather than half-working.
func registerEvents(mux *http.ServeMux) {
	evStore = newEventStore()
	mux.HandleFunc("/api/events", handleEventsAPI)
	mux.HandleFunc("/api/events/", handleEventsAPI)
	var why string
	svc, why = loadSvc()
	if svc == nil {
		fmt.Fprintf(os.Stderr, "[events] disabled: %s\n", why)
		return
	}
	// Through the hook bkn needs ~27x the file in RAM, so the safe default is
	// small; with the streaming path memory is flat and 500MB is fine.
	def := 60
	if svc.adminToken != "" {
		def = 500
	}
	MaxEventUpload = int64(envOrInt("BKN_DRIVE_EVENT_MAX_MB", def)) << 20
	fmt.Fprintf(os.Stderr, "[events] enabled as %s, up to %s per file, config %s\n",
		svc.email, humanBytes(MaxEventUpload), evStore.path)
	go sweepUploads()
	mux.HandleFunc("/e/", handleEvent)
}

// eventsOnly hides the signed-in drive UI and its API on a hostname that is
// meant for visitors only.
func eventsOnly(next http.Handler) http.Handler {
	if os.Getenv("BKN_DRIVE_EVENTS_ONLY") == "" {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if strings.HasPrefix(p, "/e/") || p == "/_health" {
			next.ServeHTTP(w, r)
			return
		}
		http.NotFound(w, r)
	})
}

func handleEvent(w http.ResponseWriter, r *http.Request) {
	// /e/<slug>[/<rest>]
	rest := strings.TrimPrefix(r.URL.Path, "/e/")
	slug, sub, _ := strings.Cut(rest, "/")
	ev := evStore.get(slug)
	if ev == nil || ev.state() == "archived" { // archived: the link is off, as if it never existed
		// Same answer for "no such event" and "bad slug": an event name is a
		// secret of sorts, so do not confirm which ones exist.
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")

	switch {
	case sub == "":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = io.WriteString(w, eventPage)
	case sub == "api/info":
		eventInfo(w, r, ev)
	case sub == "api/feedback":
		eventFeedback(w, r, ev)
	case sub == "api/unlock":
		eventUnlock(w, r, ev)
	case sub == "api/list":
		eventGuard(w, r, ev, eventList)
	case sub == "api/usage":
		eventGuard(w, r, ev, eventUsage)
	case sub == "api/upload/init":
		eventGuardL(w, r, ev, chunkByIP, uploadInit)
	case sub == "api/upload/chunk":
		eventGuardL(w, r, ev, chunkByIP, uploadChunk)
	case sub == "api/upload/status":
		eventGuardL(w, r, ev, chunkByIP, uploadStatus)
	case sub == "api/upload/finish":
		eventGuardL(w, r, ev, chunkByIP, uploadFinish)
	case sub == "api/upload":
		eventGuard(w, r, ev, eventUpload)
	case sub == "api/delete":
		eventGuard(w, r, ev, eventDelete)
	case strings.HasPrefix(sub, "f/"):
		eventGuard(w, r, ev, func(w http.ResponseWriter, r *http.Request, ev *Event) {
			eventFile(w, r, ev, strings.TrimPrefix(sub, "f/"))
		})
	default:
		http.NotFound(w, r)
	}
}

// eventGuard applies the password and the per-address rate limit.
func eventGuard(w http.ResponseWriter, r *http.Request, ev *Event, next func(http.ResponseWriter, *http.Request, *Event)) {
	eventGuardL(w, r, ev, apiByIP, next)
}

// eventGuardL is eventGuard with its own limiter: the chunk endpoints see far
// more requests than the rest of the API and must not starve it.
func eventGuardL(w http.ResponseWriter, r *http.Request, ev *Event, lim *limiter, next func(http.ResponseWriter, *http.Request, *Event)) {
	if !evStore.unlocked(r, ev) {
		writeAPIErr(w, &apiError{Status: 401, Type: "locked", Message: "this gallery needs a password"})
		return
	}
	if ok, retry := lim.allow(clientIP(r)); !ok {
		tooMany(w, retry, "too many requests")
		return
	}
	if err := svc.ensureFolder(ev); err != nil {
		writeAPIErr(w, err)
		return
	}
	next(w, r, ev)
}

func eventInfo(w http.ResponseWriter, r *http.Request, ev *Event) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "title": ev.Title, "locked": !evStore.unlocked(r, ev),
		"password": ev.PwHash != "", "view": ev.View, "upload": ev.uploadsOpen(),
		"delete": ev.deleteMode(), "closed": ev.state() != "open", "closes_at": ev.ClosesAt, "delete_confirm": deleteConfirms(ev), "max_bytes": MaxEventUpload, "lang": pageLang(ev), "feedback": feedbackURL() != "",
		// the footer links to the base URL, unless this hostname serves galleries only
		"home": os.Getenv("BKN_DRIVE_EVENTS_ONLY") == "", "portal": os.Getenv("BKN_DRIVE_PORTAL_LABEL"), "credit": creditHTML(),
	})
}

func eventUnlock(w http.ResponseWriter, r *http.Request, ev *Event) {
	if r.Method != http.MethodPost || ev.PwHash == "" {
		http.NotFound(w, r)
		return
	}
	ip := clientIP(r)
	if ok, retry := unlockByIP.allow(ip); !ok {
		tooMany(w, retry, "too many password attempts")
		return
	}
	var body struct {
		Password string `json:"password"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&body)
	if hashPw(ev.PwSalt, body.Password) != ev.PwHash {
		writeAPIErr(w, &apiError{Status: 403, Type: "wrong_password", Message: "wrong password"})
		return
	}
	unlockByIP.forget(ip)
	setCookie(w, r, "ev_"+ev.Slug, evStore.unlockToken(ev), 30)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func eventList(w http.ResponseWriter, r *http.Request, ev *Event) {
	uid := visitorID(w, r)
	w.Header().Set("Cache-Control", "no-store")
	if !ev.View {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "items": []any{}})
		return
	}
	value, err := svc.drive(map[string]any{"op": "ls", "path": ev.folder(), "limit": 2000})
	if err != nil {
		writeAPIErr(w, err)
		return
	}
	var ls struct {
		Entries []struct {
			Name        string `json:"name"`
			Kind        string `json:"kind"`
			Size        int64  `json:"size"`
			ContentType string `json:"content_type"`
			UpdatedAt   string `json:"updated_at"`
		} `json:"entries"`
	}
	if err := json.Unmarshal(value, &ls); err != nil {
		writeAPIErr(w, err)
		return
	}
	type item struct {
		Name string `json:"name"`
		Kind string `json:"kind"`
		Size int64  `json:"size"`
		At   string `json:"at"`
		Mine bool   `json:"mine"`
	}
	items := []item{}
	for _, e := range ls.Entries {
		if e.Kind != "file" || !validStoredName(e.Name) {
			continue
		}
		items = append(items, item{e.Name, kindOf(e.ContentType), e.Size, e.UpdatedAt,
			evStore.ownerOf(ev.Slug, e.Name) == uid})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].At > items[j].At })
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "items": items})
}

// eventFile streams one file to the visitor, honouring Range requests.
//
// It proxies instead of redirecting to bkn's signed URL for two reasons: bkn's
// file route ignores Range, and iPhone Safari will not play a video unless the
// server answers 206; and a redirect would force bkn itself onto a public
// hostname. Memory stays constant -- bytes are copied through, never buffered.
func eventFile(w http.ResponseWriter, r *http.Request, ev *Event, name string) {
	if !ev.View || !validStoredName(name) || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
		http.NotFound(w, r)
		return
	}
	value, err := svc.drive(map[string]any{"op": "download", "path": ev.folder() + "/" + name, "ttl": "5m"})
	if err != nil {
		http.NotFound(w, r)
		return
	}
	var doc struct {
		URL string `json:"url"`
	}
	if json.Unmarshal(value, &doc) != nil || doc.URL == "" {
		http.NotFound(w, r)
		return
	}
	up, err := bkn.HTTP.Get(bkn.fetchURL(doc.URL))
	if err != nil || up.StatusCode != http.StatusOK {
		if up != nil {
			up.Body.Close()
		}
		http.Error(w, "unavailable", http.StatusBadGateway)
		return
	}
	defer up.Body.Close()

	total := up.ContentLength
	h := w.Header()
	h.Set("Content-Type", mediaTypes[strings.ToLower(filepath.Ext(name))])
	h.Set("Accept-Ranges", "bytes")
	// Names are unique and never reused, so the bytes behind one never change.
	h.Set("Cache-Control", "private, max-age=86400")

	start, end, partial := parseRange(r.Header.Get("Range"), total)
	if partial && total >= 0 {
		if _, err := io.CopyN(io.Discard, up.Body, start); err != nil {
			return
		}
		h.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, total))
		h.Set("Content-Length", strconv.FormatInt(end-start+1, 10))
		w.WriteHeader(http.StatusPartialContent)
		if r.Method != http.MethodHead {
			_, _ = io.CopyN(w, up.Body, end-start+1)
		}
		return
	}
	if total >= 0 {
		h.Set("Content-Length", strconv.FormatInt(total, 10))
	}
	if r.Method != http.MethodHead {
		_, _ = io.Copy(w, up.Body)
	}
}

// parseRange understands the single-range forms browsers send for media:
// "bytes=a-b", "bytes=a-" and "bytes=-n". Anything else is served whole, which
// is always a valid answer to a Range request.
func parseRange(h string, total int64) (start, end int64, ok bool) {
	if !strings.HasPrefix(h, "bytes=") || total <= 0 || strings.Contains(h, ",") {
		return 0, 0, false
	}
	a, b, found := strings.Cut(strings.TrimPrefix(h, "bytes="), "-")
	if !found {
		return 0, 0, false
	}
	switch {
	case a == "" && b != "": // last n bytes
		n, err := strconv.ParseInt(b, 10, 64)
		if err != nil || n <= 0 {
			return 0, 0, false
		}
		if n > total {
			n = total
		}
		return total - n, total - 1, true
	case a != "":
		s, err := strconv.ParseInt(a, 10, 64)
		if err != nil || s < 0 || s >= total {
			return 0, 0, false
		}
		e := total - 1
		if b != "" {
			v, err := strconv.ParseInt(b, 10, 64)
			if err != nil || v < s {
				return 0, 0, false
			}
			if v < e {
				e = v
			}
		}
		return s, e, true
	}
	return 0, 0, false
}

func eventUpload(w http.ResponseWriter, r *http.Request, ev *Event) {
	if r.Method != http.MethodPost || !ev.uploadsOpen() {
		writeAPIErr(w, &apiError{Status: 403, Type: "forbidden", Message: "uploads are closed for this gallery"})
		return
	}
	if ok, retry := uploadByIP.allow(clientIP(r)); !ok {
		tooMany(w, retry, "too many uploads from this address")
		return
	}
	uid := visitorID(w, r)
	r.Body = http.MaxBytesReader(w, r.Body, MaxEventUpload+(1<<20))
	mr, err := r.MultipartReader()
	if err != nil {
		writeAPIErr(w, &apiError{Status: 400, Type: "validation_error", Message: "expected a multipart upload"})
		return
	}
	for {
		part, err := mr.NextPart()
		if err != nil {
			writeAPIErr(w, &apiError{Status: 400, Type: "validation_error", Message: "no file in the form"})
			return
		}
		if part.FormName() != "file" || part.FileName() == "" {
			continue
		}
		name, ctype, ok := storedName(part.FileName())
		if !ok {
			writeAPIErr(w, &apiError{Status: 415, Type: "unsupported", Message: "only photos and videos can be added"})
			return
		}
		bigUploads <- struct{}{}
		var out json.RawMessage
		if svc.adminToken != "" {
			out, err = svc.uploadRaw(ev, name, ctype, part)
		} else {
			out, err = svc.uploadStream(ev, name, ctype, part)
		}
		<-bigUploads
		if err != nil {
			vigieTrack(r, "/e/"+ev.Slug, "upload_failed", uid, map[string]any{
				"event": ev.Slug, "type": ctype, "reason": err.Error()})
		}
		if err != nil {
			var mbe *http.MaxBytesError
			if errors.As(err, &mbe) {
				err = &apiError{Status: 413, Type: "too_large", Message: "over the " + humanBytes(MaxEventUpload) + " limit"}
			}
			writeAPIErr(w, err)
			return
		}
		evStore.setOwner(ev.Slug, name, uid)
		var done struct {
			Entry struct {
				Size int64 `json:"size"`
			} `json:"entry"`
		}
		_ = json.Unmarshal(out, &done)
		vigieTrack(r, "/e/"+ev.Slug, "upload", uid, map[string]any{
			"event": ev.Slug, "file": name, "type": ctype, "kind": kindOf(ctype), "bytes": done.Entry.Size})
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write(out)
		return
	}
}

func eventDelete(w http.ResponseWriter, r *http.Request, ev *Event) {
	var body struct {
		Name string `json:"name"`
	}
	if r.Method != http.MethodPost || json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&body) != nil || !validStoredName(body.Name) {
		writeAPIErr(w, &apiError{Status: 400, Type: "validation_error", Message: "name is required"})
		return
	}
	uid := visitorID(w, r)
	mode := ev.deleteMode()
	allowed := mode == "any" || (mode == "own" && evStore.ownerOf(ev.Slug, body.Name) == uid)
	// Every attempt is worth knowing about, allowed or not: a denied one is
	// the signal that people expect to be able to delete.
	vigieTrack(r, "/e/"+ev.Slug, "delete_attempt", uid, map[string]any{
		"event": ev.Slug, "file": body.Name, "allowed": allowed, "mode": mode,
	})
	if !allowed {
		writeAPIErr(w, &apiError{Status: 403, Type: "forbidden", Message: "you cannot delete this"})
		return
	}
	// rm moves to the drive's bin, so an organiser can restore a mistake.
	if _, err := svc.drive(map[string]any{"op": "rm", "path": ev.folder() + "/" + body.Name}); err != nil {
		writeAPIErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// pageLang is the event's default language: its own setting, else the
// instance's BKN_DRIVE_DEFAULT_LANG, else English. Visitors can still switch
// on the page.
func pageLang(ev *Event) string {
	for _, l := range []string{ev.Lang, os.Getenv("BKN_DRIVE_DEFAULT_LANG")} {
		if l == "fr" || l == "en" {
			return l
		}
	}
	return "en"
}

// eventUsage reports how full the drive is. The quota belongs to the drive
// account, which every event shares, so "used / quota" is account-wide; the
// event's own file count and size come from its folder listing (and only when
// visitors may see the gallery at all).
func eventUsage(w http.ResponseWriter, r *http.Request, ev *Event) {
	w.Header().Set("Cache-Control", "no-store")
	value, err := svc.drive(map[string]any{"op": "quota"})
	if err != nil {
		writeAPIErr(w, err)
		return
	}
	var q struct {
		Limits struct {
			Max int64 `json:"max_storage_bytes"`
		} `json:"limits"`
		Usage struct {
			Used   int64 `json:"used_bytes"`
			Binned int64 `json:"binned_bytes"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(value, &q); err != nil {
		writeAPIErr(w, err)
		return
	}
	out := map[string]any{"ok": true, "used_bytes": q.Usage.Used, "max_bytes": q.Limits.Max}
	if ev.View {
		if ls, err := svc.drive(map[string]any{"op": "ls", "path": ev.folder(), "limit": 5000}); err == nil {
			var l struct {
				Entries []struct {
					Kind string `json:"kind"`
					Size int64  `json:"size"`
				} `json:"entries"`
			}
			if json.Unmarshal(ls, &l) == nil {
				var files, bytes int64
				for _, e := range l.Entries {
					if e.Kind == "file" {
						files++
						bytes += e.Size
					}
				}
				out["event_files"], out["event_bytes"] = files, bytes
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// deleteConfirms is how many times the page asks before a delete: two unless
// the event says one. It is a guard against fat fingers on a phone, enforced by
// the page, not an access rule: who may delete is the --delete mode.
func deleteConfirms(ev *Event) int {
	if ev.Confirm == 1 {
		return 1
	}
	return 2
}
