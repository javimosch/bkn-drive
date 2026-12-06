package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Changing your own password.
//
//	POST /api/password   {"current":"...","new":"..."}
//
// bkn does the real work (POST /v1/auth/password, with the person's own token and their
// current password, no admin token involved). Two things about bkn shape this file:
//
//   - bkn ends EVERY session of an account whose password changes, including the one
//     making the change. So the current session is re-established straight away with the
//     new password, or the person would be signed out when the 15-minute access token ends.
//   - because of that, other browsers' sessions stop working within that window anyway.
//     revoke_other_sessions only decides whether they also stop IMMEDIATELY: our copy of
//     their session is dropped now instead of when its next refresh fails.

// 5 attempts per 15 minutes per account: below bkn's own throttle of 10, so a stolen session
// cannot be used to guess the current password and lock the owner out of signing in.
var passwordByAccount = newLimiter(5, 15*time.Minute)

// sameOriginJSON is the guard for state-changing calls made with the session cookie: a page
// on another site can make the browser send the cookie, but cannot send JSON from a foreign
// origin without a preflight this server never grants.
func sameOriginJSON(w http.ResponseWriter, r *http.Request) bool {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		writeAPIErr(w, &apiError{Status: 415, Type: "validation_error", Message: "send JSON"})
		return false
	}
	if o := r.Header.Get("Origin"); o != "" {
		if u := parseHost(o); u == "" || u != r.Host {
			writeAPIErr(w, &apiError{Status: 403, Type: "forbidden", Message: "cross-site request refused"})
			return false
		}
	}
	return true
}

func parseHost(origin string) string {
	i := strings.Index(origin, "://")
	if i < 0 {
		return ""
	}
	return strings.TrimRight(origin[i+3:], "/")
}

// ChangePassword calls bkn's change-password with the caller's own access token.
// bkn answers 401 both for an expired token and for a wrong current password; the error
// type tells them apart, and confusing them would sign the person out for a typo.
func (c *bknClient) ChangePassword(token, current, next string) error {
	raw, _ := json.Marshal(map[string]string{"current_password": current, "new_password": next})
	req, err := http.NewRequest(http.MethodPost, c.Base+"/v1/auth/password", bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return &apiError{Status: 0, Type: "unreachable", Message: "bkn is unreachable: " + err.Error()}
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode == http.StatusOK {
		return nil
	}
	var env struct {
		Error struct {
			Type string `json:"type"`
		} `json:"error"`
	}
	_ = json.Unmarshal(body, &env)
	switch {
	case resp.StatusCode == http.StatusUnauthorized && env.Error.Type == "bad_credentials":
		return &apiError{Status: 403, Type: "wrong_password", Message: "the current password is not right"}
	case resp.StatusCode == http.StatusUnauthorized:
		return errUnauthorized
	case resp.StatusCode == http.StatusTooManyRequests:
		return &apiError{Status: 429, Type: "rate_limited", Message: "too many attempts for this account; try again later"}
	}
	return decodeErr(resp.StatusCode, body)
}

// dropOthers forgets every other session of this account and returns how many.
func (s *sessionStore) dropOthers(email, keepID string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for id, sess := range s.byID {
		if id != keepID && strings.EqualFold(sess.Email, email) {
			delete(s.byID, id)
			delete(s.refreshing, id)
			n++
		}
	}
	if n > 0 {
		s.save()
	}
	return n
}

func handlePassword(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false})
		return
	}
	if !sameOriginJSON(w, r) {
		return
	}
	id, sess, err := sessions.get(r)
	if err != nil {
		writeAPIErr(w, err)
		return
	}
	// The galleries sign in as this account with a password kept in a file: changing it
	// here would break every gallery until someone edits that file.
	if isServiceAccount(sess.Email) {
		writeAPIErr(w, &apiError{Status: 403, Type: "forbidden", Message: "this account's password is managed by the server"})
		return
	}
	var body struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 1<<14)).Decode(&body) != nil {
		writeAPIErr(w, &apiError{Status: 400, Type: "validation_error", Message: "body must be JSON"})
		return
	}
	cfg := currentConfig()
	n := len([]rune(body.New))
	switch {
	case n < cfg.effectiveMin():
		writeAPIErr(w, &apiError{Status: 400, Type: "weak_password", Message: fmt.Sprintf("the new password needs at least %d characters", cfg.effectiveMin())})
		return
	case n > maxPasswordLen:
		writeAPIErr(w, &apiError{Status: 400, Type: "validation_error", Message: fmt.Sprintf("the new password is limited to %d characters", maxPasswordLen)})
		return
	case body.New == body.Current:
		writeAPIErr(w, &apiError{Status: 400, Type: "validation_error", Message: "the new password must be different from the current one"})
		return
	}
	key := strings.ToLower(strings.TrimSpace(sess.Email))
	if ok, retry := passwordByAccount.allow(key); !ok {
		tooMany(w, retry, "too many password attempts for this account")
		return
	}

	changed := false
	withBkn(w, r, func(token string) error {
		if err := bkn.ChangePassword(token, body.Current, body.New); err != nil {
			return err
		}
		changed = true
		return nil
	})
	if !changed {
		return // withBkn already answered
	}
	passwordByAccount.forget(key)

	dropped := 0
	if cfg.RevokeOtherSessions {
		dropped = sessions.dropOthers(sess.Email, id)
	}
	// bkn ended this session's refresh token too: sign in again with the new password.
	toks, _, lerr := bkn.Login(sess.Email, body.New)
	if lerr != nil {
		sessions.drop(w, r)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "signed_out": true,
			"message": "password changed; please sign in again"})
		return
	}
	sessions.update(id, func(s *session) { s.Access, s.Refresh = toks.Access, toks.Refresh })
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "other_sessions_dropped_now": dropped,
		"others_signed_out_immediately": cfg.RevokeOtherSessions})
}
