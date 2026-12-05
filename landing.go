package main

import (
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"strings"
)

// The front door.
//
//	/        signed out -> a landing page   | signed in -> the drive
//	/login   the sign-in form (also reachable as /#/login from the landing page)
//
// The landing page is whatever BKN_DRIVE_LANDING_FILE points at, read on every
// request so editing the file needs no restart; without it, a plain built-in
// page is shown. That is how one deployment says who it is for and why, while
// the code stays generic.

func landingHTML() []byte {
	if p := os.Getenv("BKN_DRIVE_LANDING_FILE"); p != "" {
		if raw, err := os.ReadFile(p); err == nil {
			return raw
		} else {
			fmt.Fprintf(os.Stderr, "[landing] %s unreadable, using the built-in page: %v\n", p, err)
		}
	}
	raw, _ := uiFiles.ReadFile("ui/landing.html")
	return raw
}

// rootHandler routes the base URL. static serves the app's own files.
func rootHandler(ui fs.FS, static http.Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			if _, _, err := sessions.get(r); err != nil {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.Header().Set("Cache-Control", "no-cache")
				_, _ = w.Write(landingHTML())
				return
			}
			serveApp(w, r, ui)
		case "/login":
			serveApp(w, r, ui)
		default:
			static.ServeHTTP(w, r)
		}
	}
}

// isServiceAccount is the account the event galleries act as. Its password is
// never accepted at the sign-in form: bkn throttles failures per email (10 in a
// rolling 15 minutes) and refuses even the right password while that is active,
// so anyone sending wrong passwords for this address could take every gallery
// down. The owner reaches that drive through the auto-login key link instead.
func isServiceAccount(email string) bool {
	svc := strings.TrimSpace(os.Getenv("BKN_DRIVE_EVENT_EMAIL"))
	return svc != "" && strings.EqualFold(strings.TrimSpace(email), svc)
}
