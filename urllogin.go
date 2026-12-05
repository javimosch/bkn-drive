package main

import (
	"encoding/base64"
	"net/http"
	"os"
	"strings"
)

// Sign in by link, OPT-IN:
//
//	BKN_DRIVE_URL_LOGIN=1
//
//	https://host/?c=<base64 of "email:password">          (also /login?c=...)
//
// The server signs the person in, drops the credentials from the address bar by
// redirecting to /, and shows nothing about why a link failed (it just lands on
// the sign-in form).
//
// This is convenient for a private bookmark page and weaker than anything else
// here: the credentials are a reusable password inside a link, base64 is
// encoding rather than protection, and a URL can end up in browser history, a
// screenshot, or a log somewhere between the person and this process. Leave it
// off unless you accept that, and use an account that holds nothing precious.
// The auto-login key (BKN_DRIVE_AUTOLOGIN_KEY) is the same idea with a
// revocable key instead of the account's password.

// decodeURLCreds accepts the base64 variants people actually produce (URL-safe
// or standard, with or without padding). A '+' in a query string arrives as a
// space, so that is undone first.
func decodeURLCreds(c string) (email, password string, ok bool) {
	c = strings.ReplaceAll(strings.TrimSpace(c), " ", "+")
	for _, enc := range []*base64.Encoding{base64.RawURLEncoding, base64.URLEncoding, base64.RawStdEncoding, base64.StdEncoding} {
		raw, err := enc.DecodeString(c)
		if err != nil {
			continue
		}
		s := string(raw)
		// split at the FIRST colon: an email has none, a password may
		if i := strings.Index(s, ":"); i > 0 && i < len(s)-1 {
			return s[:i], s[i+1:], true
		}
	}
	return "", "", false
}

func handleURLLogin(next http.Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c := r.URL.Query().Get("c")
		if os.Getenv("BKN_DRIVE_URL_LOGIN") != "1" || c == "" || (r.URL.Path != "/" && r.URL.Path != "/login") {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		fail := func() { http.Redirect(w, r, "/login", http.StatusFound) } // the query is dropped here too

		// Guessing is the attack this invites, so it shares the sign-in budgets.
		ip := clientIP(r)
		if ok, _ := loginByIP.allow(ip); !ok {
			fail()
			return
		}
		email, password, ok := decodeURLCreds(c)
		if !ok || isServiceAccount(email) { // the events account never signs in with a password
			fail()
			return
		}
		account := strings.ToLower(strings.TrimSpace(email))
		if ok, _ := loginByAccount.allow(account); !ok {
			fail()
			return
		}
		toks, who, err := bkn.Login(strings.TrimSpace(email), password)
		if err != nil {
			fail()
			return
		}
		loginByIP.forget(ip)
		loginByAccount.forget(account)
		sessions.create(w, r, &session{Email: who, Access: toks.Access, Refresh: toks.Refresh}, true)
		http.Redirect(w, r, "/", http.StatusFound)
	}
}
