package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

// Chunked uploads for big files.
//
// A single request carrying a 250MB video over a mobile connection can run for
// many minutes, and anything in front of this process (Traefik v3 reads a whole
// request within 60s by default) will cut it. So large files are sent as a
// series of short requests the page sizes to take ~20s each, and a failed one is
// simply retried from where the server says it is:
//
//	POST api/upload/init   {name,size,type}   -> {id,name}
//	POST api/upload/chunk?id=&offset=  <raw>  -> {offset}   (409 + offset if out of step)
//	GET  api/upload/status?id=                -> {offset}
//	POST api/upload/finish {id}               -> the new entry (same as a plain upload)
//
// Chunks are appended to a temp file; finish hands the assembled file to the
// same streaming path as a small upload.

const (
	maxChunk      = 64 << 20
	staleUploads  = 3 * time.Hour
	chunkReqLimit = 1200 // per address per minute; a 500MB file is ~100+ requests
)

var (
	chunkByIP = newLimiter(chunkReqLimit, time.Minute)
	uploads   = struct {
		sync.Mutex
		m map[string]*chunkUpload
	}{m: map[string]*chunkUpload{}}
)

type chunkUpload struct {
	mu      sync.Mutex
	id      string
	slug    string
	name    string
	ctype   string
	uid     string
	size    int64 // declared total
	got     int64 // bytes safely on disk
	path    string
	touched time.Time
}

func uploadTmpDir() string {
	return envOr("BKN_DRIVE_EVENT_TMP_DIR", filepath.Join(os.TempDir(), "bkn-drive-uploads"))
}

func lookupUpload(id, slug string) *chunkUpload {
	uploads.Lock()
	defer uploads.Unlock()
	u := uploads.m[id]
	if u == nil || u.slug != slug {
		return nil
	}
	return u
}

func dropUpload(u *chunkUpload) {
	uploads.Lock()
	delete(uploads.m, u.id)
	uploads.Unlock()
	_ = os.Remove(u.path)
}

// sweepUploads removes temp files nobody finished: abandoned tabs, dead phones,
// and anything left by a restart (the map is memory-only, the files are not).
func sweepUploads() {
	dir := uploadTmpDir()
	_ = os.MkdirAll(dir, 0o755)
	for {
		now := time.Now()
		uploads.Lock()
		for id, u := range uploads.m {
			if now.Sub(u.touched) > staleUploads {
				delete(uploads.m, id)
				_ = os.Remove(u.path)
			}
		}
		uploads.Unlock()
		if entries, err := os.ReadDir(dir); err == nil {
			for _, e := range entries {
				if info, err := e.Info(); err == nil && now.Sub(info.ModTime()) > staleUploads {
					uploads.Lock()
					_, live := uploads.m[e.Name()[:len(e.Name())-len(filepath.Ext(e.Name()))]]
					uploads.Unlock()
					if !live {
						_ = os.Remove(filepath.Join(dir, e.Name()))
					}
				}
			}
		}
		time.Sleep(15 * time.Minute)
	}
}

func uploadInit(w http.ResponseWriter, r *http.Request, ev *Event) {
	if r.Method != http.MethodPost || !ev.uploadsOpen() {
		writeAPIErr(w, &apiError{Status: 403, Type: "forbidden", Message: "uploads are closed for this gallery"})
		return
	}
	if ok, retry := uploadByIP.allow(clientIP(r)); !ok {
		tooMany(w, retry, "too many uploads from this address")
		return
	}
	var body struct {
		Name string `json:"name"`
		Size int64  `json:"size"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&body) != nil || body.Size <= 0 {
		writeAPIErr(w, &apiError{Status: 400, Type: "validation_error", Message: "name and size are required"})
		return
	}
	name, ctype, ok := storedName(body.Name)
	if !ok {
		writeAPIErr(w, &apiError{Status: 415, Type: "unsupported", Message: "only photos and videos can be added"})
		return
	}
	if body.Size > MaxEventUpload {
		writeAPIErr(w, &apiError{Status: 413, Type: "too_large", Message: "over the " + humanBytes(MaxEventUpload) + " limit"})
		return
	}
	// Refuse now rather than after the visitor has sent 250MB.
	if free, ok := driveFreeBytes(); ok && body.Size > free {
		writeAPIErr(w, &apiError{Status: 413, Type: "quota", Message: "not enough space left in the drive for this file"})
		return
	}
	rnd := make([]byte, 16)
	_, _ = rand.Read(rnd)
	id := hex.EncodeToString(rnd)
	dir := uploadTmpDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		writeAPIErr(w, err)
		return
	}
	path := filepath.Join(dir, id+".part")
	if f, err := os.Create(path); err != nil {
		writeAPIErr(w, err)
		return
	} else {
		f.Close()
	}
	u := &chunkUpload{id: id, slug: ev.Slug, name: name, ctype: ctype, uid: visitorID(w, r),
		size: body.Size, path: path, touched: time.Now()}
	uploads.Lock()
	uploads.m[id] = u
	uploads.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id, "name": name})
}

// driveFreeBytes is the room left under the quota; ok is false when unknown.
func driveFreeBytes() (int64, bool) {
	if svc == nil {
		return 0, false
	}
	value, err := svc.drive(map[string]any{"op": "quota"})
	if err != nil {
		return 0, false
	}
	var q struct {
		Usage struct {
			Free int64 `json:"free_bytes"`
		} `json:"usage"`
	}
	if json.Unmarshal(value, &q) != nil {
		return 0, false
	}
	return q.Usage.Free, true
}

func uploadChunk(w http.ResponseWriter, r *http.Request, ev *Event) {
	u := lookupUpload(r.URL.Query().Get("id"), ev.Slug)
	if r.Method != http.MethodPost && r.Method != http.MethodPut || u == nil {
		writeAPIErr(w, &apiError{Status: 404, Type: "not_found", Message: "unknown upload; start it again"})
		return
	}
	off, err := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
	if err != nil || off < 0 {
		writeAPIErr(w, &apiError{Status: 400, Type: "validation_error", Message: "offset is required"})
		return
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	u.touched = time.Now()
	if off != u.got {
		// The client is out of step (a retry after a lost response). Tell it
		// where the server really is instead of corrupting the file.
		writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "offset": u.got,
			"error": map[string]any{"type": "out_of_step", "message": "resume from the given offset"}})
		return
	}
	f, err := os.OpenFile(u.path, os.O_WRONLY, 0o644)
	if err != nil {
		writeAPIErr(w, err)
		return
	}
	defer f.Close()
	// Drop any half-written remnant of an earlier attempt before appending.
	if err := f.Truncate(u.got); err != nil {
		writeAPIErr(w, err)
		return
	}
	if _, err := f.Seek(u.got, io.SeekStart); err != nil {
		writeAPIErr(w, err)
		return
	}
	room := u.size - u.got
	n, err := io.Copy(f, io.LimitReader(http.MaxBytesReader(w, r.Body, maxChunk), room+1))
	if err != nil || n > room {
		_ = f.Truncate(u.got) // a cut or oversized chunk leaves no trace
		msg := "the chunk was interrupted"
		if err == nil {
			msg = "more data than the declared size"
		}
		writeAPIErr(w, &apiError{Status: 400, Type: "bad_chunk", Message: msg})
		return
	}
	u.got += n
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "offset": u.got})
}

func uploadStatus(w http.ResponseWriter, r *http.Request, ev *Event) {
	u := lookupUpload(r.URL.Query().Get("id"), ev.Slug)
	if u == nil {
		writeAPIErr(w, &apiError{Status: 404, Type: "not_found", Message: "unknown upload; start it again"})
		return
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	u.touched = time.Now()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "offset": u.got, "size": u.size})
}

func uploadFinish(w http.ResponseWriter, r *http.Request, ev *Event) {
	var body struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&body)
	u := lookupUpload(body.ID, ev.Slug)
	if r.Method != http.MethodPost || u == nil {
		writeAPIErr(w, &apiError{Status: 404, Type: "not_found", Message: "unknown upload; start it again"})
		return
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.got != u.size {
		writeAPIErr(w, &apiError{Status: 409, Type: "incomplete",
			Message: fmt.Sprintf("received %d of %d bytes", u.got, u.size)})
		return
	}
	f, err := os.Open(u.path)
	if err != nil {
		writeAPIErr(w, err)
		return
	}
	defer f.Close()

	bigUploads <- struct{}{}
	var out json.RawMessage
	if svc.adminToken != "" {
		out, err = svc.uploadRaw(ev, u.name, u.ctype, f)
	} else {
		out, err = svc.uploadStream(ev, u.name, u.ctype, f)
	}
	<-bigUploads
	if err != nil {
		vigieTrack(r, "/e/"+ev.Slug, "upload_failed", u.uid, map[string]any{
			"event": ev.Slug, "type": u.ctype, "reason": err.Error(), "chunked": true})
		dropUpload(u)
		writeAPIErr(w, err)
		return
	}
	evStore.setOwner(ev.Slug, u.name, u.uid)
	var done struct {
		Entry struct {
			Size int64 `json:"size"`
		} `json:"entry"`
	}
	_ = json.Unmarshal(out, &done)
	vigieTrack(r, "/e/"+ev.Slug, "upload", u.uid, map[string]any{
		"event": ev.Slug, "file": u.name, "type": u.ctype, "kind": kindOf(u.ctype),
		"bytes": done.Entry.Size, "chunked": true})
	dropUpload(u)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusCreated)
	_, _ = w.Write(out)
}
