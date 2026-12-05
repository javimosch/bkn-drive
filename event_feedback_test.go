package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFeedbackRelay(t *testing.T) {
	var got map[string]string
	inbox := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &got)
		w.Write([]byte(`{"ok":true}`))
	}))
	defer inbox.Close()
	t.Setenv("BKN_DRIVE_FEEDBACK_URL", inbox.URL)
	feedbackByIP.reset()
	ev := &Event{Slug: "spring-fair"}

	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/e/spring-fair/api/feedback", strings.NewReader(body))
		req.Header.Set("User-Agent", "TestAgent/1.0")
		rec := httptest.NewRecorder()
		eventFeedback(rec, req, ev)
		return rec
	}

	if rec := post(`{"message":"  la vidéo ne se lance pas  ","contact":"a@b.fr"}`); rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	if got["app"] != "bkn-drive" || got["kind"] != "bug" || got["message"] != "la vidéo ne se lance pas" || got["id"] == "" {
		t.Errorf("bad relay payload: %v", got)
	}
	if !strings.Contains(got["context"], "event=spring-fair") || !strings.Contains(got["context"], "contact=a@b.fr") {
		t.Errorf("context lacks event/contact: %q", got["context"])
	}
	if rec := post(`{"message":"   "}`); rec.Code != 400 {
		t.Errorf("empty message must be refused, got %d", rec.Code)
	}
	long := `{"message":"` + strings.Repeat("é", 5000) + `"}`
	post(long)
	if n := len([]rune(got["message"])); n != maxFeedbackChars {
		t.Errorf("message not capped: %d runes", n)
	}

	t.Setenv("BKN_DRIVE_FEEDBACK_URL", "")
	if rec := post(`{"message":"x"}`); rec.Code != 404 {
		t.Errorf("feature must be off without a URL, got %d", rec.Code)
	}
}
