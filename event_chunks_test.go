package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func decode(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatalf("not JSON (%d): %s", rec.Code, rec.Body.String())
	}
	return m
}

func TestChunkedUploadProtocol(t *testing.T) {
	t.Setenv("BKN_DRIVE_EVENT_TMP_DIR", t.TempDir())
	svc = nil // no drive in unit tests: the quota pre-check is skipped
	ev := &Event{Slug: "party", Upload: true}

	do := func(h func(http.ResponseWriter, *http.Request, *Event), method, url, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, url, strings.NewReader(body))
		rec := httptest.NewRecorder()
		h(rec, req, ev)
		return rec
	}

	// bad extension and bad size are refused before anything is stored
	if rec := do(uploadInit, "POST", "/", `{"name":"x.exe","size":10}`); rec.Code != 415 {
		t.Errorf("exe: %d", rec.Code)
	}
	if rec := do(uploadInit, "POST", "/", `{"name":"a.jpg","size":0}`); rec.Code != 400 {
		t.Errorf("zero size: %d", rec.Code)
	}
	if rec := do(uploadInit, "POST", "/", `{"name":"a.jpg","size":99999999999}`); rec.Code != 413 {
		t.Errorf("huge: %d", rec.Code)
	}

	rec := do(uploadInit, "POST", "/", `{"name":"Holiday Clip.MP4","size":10}`)
	m := decode(t, rec)
	id, _ := m["id"].(string)
	if rec.Code != 200 || id == "" || !strings.HasSuffix(m["name"].(string), ".mp4") {
		t.Fatalf("init: %d %v", rec.Code, m)
	}
	u := lookupUpload(id, "party")
	if u == nil || lookupUpload(id, "other-event") != nil {
		t.Fatal("an upload must belong to its own event only")
	}

	chunk := func(off, body string) *httptest.ResponseRecorder {
		return do(uploadChunk, "POST", "/?id="+id+"&offset="+off, body)
	}
	if m := decode(t, chunk("0", "01234")); m["offset"] != float64(5) {
		t.Fatalf("first chunk: %v", m)
	}
	// a retry after a lost response: out of step, server says where it is
	rec = chunk("0", "01234")
	if m := decode(t, rec); rec.Code != 409 || m["offset"] != float64(5) {
		t.Errorf("replayed chunk: %d %v", rec.Code, m)
	}
	// more data than declared leaves no trace
	rec = chunk("5", "56789EXTRA")
	if rec.Code != 400 {
		t.Errorf("oversized chunk: %d", rec.Code)
	}
	if m := decode(t, do(uploadStatus, "GET", "/?id="+id, "")); m["offset"] != float64(5) {
		t.Errorf("a refused chunk moved the offset: %v", m)
	}
	if m := decode(t, chunk("5", "56789")); m["offset"] != float64(10) {
		t.Fatalf("second chunk: %v", m)
	}
	got, _ := os.ReadFile(u.path)
	if string(got) != "0123456789" {
		t.Errorf("assembled %q", got)
	}
	if rec := do(uploadChunk, "POST", "/?id=nope&offset=0", "x"); rec.Code != 404 {
		t.Errorf("unknown id: %d", rec.Code)
	}
	// finish before the end is refused (here it is complete, so check an early one)
	rec = do(uploadInit, "POST", "/", `{"name":"b.jpg","size":4}`)
	id2, _ := decode(t, rec)["id"].(string)
	svc = &svcAccount{} // finish would reach the drive; the early refusal happens first
	if rec := do(uploadFinish, "POST", "/", `{"id":"`+id2+`"}`); rec.Code != 409 {
		t.Errorf("early finish: %d", rec.Code)
	}
	svc = nil
	dropUpload(u)
	if _, err := os.Stat(u.path); err == nil {
		t.Error("temp file must be removed")
	}
}
