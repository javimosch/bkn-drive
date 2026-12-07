package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// "Report a problem" on the event page. The visitor's note is relayed to the
// shared feedback inbox (machin-feedback, cli-feedback-spec) so bug reports from
// every app land in one place:
//
//	BKN_DRIVE_FEEDBACK_URL=https://feedback.example.org/v1/feedback
//
// It is relayed from the server rather than posted from the browser: no CORS to
// configure, the endpoint stays in config, and the inbox only ever sees a body
// this process built. Unset, the link is not shown.
var (
	feedbackByIP   = newLimiter(5, time.Hour)
	feedbackClient = &http.Client{Timeout: 5 * time.Second}
)

const maxFeedbackChars = 2000

func feedbackURL() string { return os.Getenv("BKN_DRIVE_FEEDBACK_URL") }

func eventFeedback(w http.ResponseWriter, r *http.Request, ev *Event) {
	if r.Method != http.MethodPost || feedbackURL() == "" {
		http.NotFound(w, r)
		return
	}
	if ok, retry := feedbackByIP.allow(clientIP(r)); !ok {
		tooMany(w, retry, "too many reports from this address")
		return
	}
	var body struct {
		Message string `json:"message"`
		Contact string `json:"contact"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&body) != nil {
		writeAPIErr(w, &apiError{Status: 400, Type: "validation_error", Message: "body must be JSON"})
		return
	}
	msg := strings.TrimSpace(body.Message)
	if msg == "" {
		writeAPIErr(w, &apiError{Status: 400, Type: "validation_error", Message: "message is required"})
		return
	}
	if len([]rune(msg)) > maxFeedbackChars {
		msg = string([]rune(msg)[:maxFeedbackChars])
	}

	// Context for whoever reads it: which gallery, what device. The contact is
	// whatever the visitor chose to type, and only if they typed it.
	ctx := fmt.Sprintf("event=%s ua=%s", ev.Slug, truncate(r.UserAgent(), 160))
	if c := strings.TrimSpace(body.Contact); c != "" {
		ctx += " contact=" + truncate(c, 120)
	}
	idb := make([]byte, 8)
	_, _ = rand.Read(idb)
	payload, _ := json.Marshal(map[string]string{
		"app": "bkn-drive", "version": Version, "kind": "bug", "message": msg,
		"context": ctx, "reporter": "event-visitor", "id": hex.EncodeToString(idb),
	})
	req, _ := http.NewRequest(http.MethodPost, feedbackURL(), bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	resp, err := feedbackClient.Do(req)
	if err != nil || resp.StatusCode >= 300 {
		if resp != nil {
			resp.Body.Close()
		}
		fmt.Fprintf(os.Stderr, "[feedback] relay failed: %v\n", err)
		writeAPIErr(w, &apiError{Status: 502, Type: "unavailable", Message: "could not send the report right now"})
		return
	}
	resp.Body.Close()
	vigieTrack(r, "/e/"+ev.Slug, "feedback_sent", visitorID(w, r), map[string]any{"event": ev.Slug})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
