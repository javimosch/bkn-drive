package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
)

// Optional audit trail in a vigie instance (privacy-first analytics):
//
//	VIGIE_URL=https://vigie.example.org   VIGIE_SITE=drive.example.org
//
// Used for events that someone should be able to look back at -- today, delete
// attempts on event galleries. It is strictly best-effort: asynchronous, short
// timeout, never affects the request, and silent unless it fails.
//
// The visitor's user agent and address are forwarded so vigie can tell people
// apart and attribute a country. vigie hashes the address with a daily salt and
// never stores it, which is the point of using it rather than a log file.
var vigieHTTP = &http.Client{Timeout: 3 * time.Second}

func vigieConfig() (url, site string) {
	return strings.TrimSuffix(os.Getenv("VIGIE_URL"), "/"), os.Getenv("VIGIE_SITE")
}

// vigieTrack reports one server-side event. uid is a stable anonymous id (the
// visitor cookie), so repeated attempts by one person group together.
func vigieTrack(r *http.Request, path, name, uid string, props map[string]any) {
	base, site := vigieConfig()
	if base == "" || site == "" {
		return
	}
	rawProps, _ := json.Marshal(props)
	body, _ := json.Marshal(map[string]string{
		"site": site, "t": "event", "name": name, "path": path,
		"props": string(rawProps), "uid": uid,
	})
	ip, ua, lang := clientIP(r), r.UserAgent(), r.Header.Get("Accept-Language")
	go func() {
		req, err := http.NewRequest(http.MethodPost, base+"/api/event", bytes.NewReader(body))
		if err != nil {
			return
		}
		req.Header.Set("Content-Type", "application/json")
		// Without the visitor's own agent, vigie would classify this as a bot
		// (it is a Go HTTP client) and silently leave it out of every report.
		req.Header.Set("User-Agent", ua)
		req.Header.Set("X-Forwarded-For", ip)
		if lang != "" {
			req.Header.Set("Accept-Language", lang)
		}
		resp, err := vigieHTTP.Do(req)
		if err != nil {
			fmt.Fprintf(os.Stderr, "[vigie] %s not reported: %v\n", name, err)
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 300 {
			fmt.Fprintf(os.Stderr, "[vigie] %s not reported: HTTP %d (is site %q registered?)\n", name, resp.StatusCode, site)
		}
	}()
}
