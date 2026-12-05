package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestVigieTrackForwardsTheVisitor(t *testing.T) {
	got := make(chan map[string]any, 1)
	hdr := make(chan http.Header, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var m map[string]any
		_ = json.Unmarshal(raw, &m)
		got <- m
		hdr <- r.Header.Clone()
	}))
	defer srv.Close()
	t.Setenv("VIGIE_URL", srv.URL+"/")
	t.Setenv("VIGIE_SITE", "drive.example.org")

	req := httptest.NewRequest("POST", "/e/party/api/delete", nil)
	req.Header.Set("User-Agent", "Mozilla/5.0 (iPhone)")
	req.RemoteAddr = "127.0.0.1:1234"
	req.Header.Set("X-Forwarded-For", "203.0.113.9")
	vigieTrack(req, "/e/party", "delete_attempt", "uid123", map[string]any{"allowed": false})

	select {
	case m := <-got:
		if m["site"] != "drive.example.org" || m["name"] != "delete_attempt" || m["uid"] != "uid123" || m["t"] != "event" {
			t.Errorf("bad payload: %v", m)
		}
		var props map[string]any
		_ = json.Unmarshal([]byte(m["props"].(string)), &props)
		if props["allowed"] != false {
			t.Errorf("props not carried: %v", m["props"])
		}
		h := <-hdr
		if h.Get("User-Agent") != "Mozilla/5.0 (iPhone)" || h.Get("X-Forwarded-For") != "203.0.113.9" {
			t.Errorf("visitor not forwarded: ua=%q xff=%q", h.Get("User-Agent"), h.Get("X-Forwarded-For"))
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no event reached vigie")
	}
}

func TestVigieOffWithoutConfig(t *testing.T) {
	t.Setenv("VIGIE_URL", "")
	t.Setenv("VIGIE_SITE", "")
	vigieTrack(httptest.NewRequest("POST", "/", nil), "/", "x", "u", nil) // must not panic or block
}
