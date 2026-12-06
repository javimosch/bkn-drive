package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
)

// Invitations, the web side. The logic itself runs inside bkn (bkn-scripts/drive-invite.js and
// drive-invite-hook.js); this file only carries requests to it and signs the person in once
// they have chosen a password.
//
//	GET  /invite/<token>            the page: greets them, asks for a password
//	POST /api/invite/peek           {token}            who the invitation is for
//	POST /api/invite/accept         {token,password}   sets the password, signs them in
//	GET  /api/invites               invitations for the groups you own
//	POST /api/invites               {email,group,role,days}  create one (you must own the group)
//	POST /api/invites/revoke        {id}
//
// This process never sees an admin token and never stores a token or a password: the invitation
// token passes straight through to bkn, which checks it.

const invitePage = `<!doctype html>
<html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="robots" content="noindex,nofollow"><meta name="referrer" content="no-referrer">
<title>Welcome</title>
<style>
:root{--bg:#f7f8fa;--ink:#16181d;--mut:#6b7280;--line:#e8e9ee;--acc:#3b5bdb;--bad:#c92a2a}
@media(prefers-color-scheme:dark){:root{--bg:#121316;--ink:#eceef2;--mut:#9aa1ad;--line:#2a2d34;--acc:#8ea2ff;--bad:#f2867f}}
*{box-sizing:border-box}
body{margin:0;min-height:100vh;display:grid;place-items:center;padding:20px;background:var(--bg);color:var(--ink);font:16px/1.5 ui-sans-serif,system-ui,-apple-system,"Segoe UI",sans-serif}
.card{width:100%;max-width:26rem;background:var(--bg);border:1px solid var(--line);border-radius:14px;padding:26px}
h1{font-size:1.15rem;margin:0 0 .3rem}p{color:var(--mut);margin:0 0 1.1rem;font-size:.92rem}
label{display:block;font-size:.85rem;font-weight:600;margin-top:.9rem}
input{width:100%;margin-top:.35rem;border:1px solid var(--line);background:transparent;color:var(--ink);border-radius:9px;padding:.65rem .75rem;font:inherit}
button{width:100%;margin-top:1.2rem;border:0;border-radius:9px;background:var(--acc);color:#fff;font:inherit;font-weight:600;padding:.7rem}
button:disabled{opacity:.55}.err{color:var(--bad);font-size:.88rem;min-height:1.2em;margin-top:.7rem}.who{font-weight:600;color:var(--ink)}
.hide{display:none}
</style></head><body>
<main class="card">
  <div id="bad" class="hide"><h1 id="t-bad"></h1><p id="p-bad"></p></div>
  <form id="form" class="hide" autocomplete="off">
    <h1 id="t-ok"></h1><p id="p-ok"></p>
    <label id="l-pw" for="pw"></label><input id="pw" type="password" autocomplete="new-password">
    <label id="l-pw2" for="pw2"></label><input id="pw2" type="password" autocomplete="new-password">
    <div class="err" id="err"></div>
    <button id="go"></button>
  </form>
</main>
<script>
(function(){
var T={fr:{tbad:"Ce lien n’est pas valide",pbad:"Il a peut-être expiré, déjà servi, ou été annulé. Demandez une nouvelle invitation.",tok:"Bienvenue",pok:"Choisissez un mot de passe pour",pw:"Mot de passe",pw2:"Encore une fois",go:"Entrer",short:"Au moins {n} caractères.",mism:"Les deux ne correspondent pas.",fail:"Impossible pour le moment, réessayez."},
 en:{tbad:"This link is not valid",pbad:"It may have expired, already been used, or been cancelled. Ask for a new invitation.",tok:"Welcome",pok:"Choose a password for",pw:"Password",pw2:"Once more",go:"Continue",short:"At least {n} characters.",mism:"The two do not match.",fail:"Could not do that right now, try again."}};
var t=T["__LANG__"]||T.en;function $(i){return document.getElementById(i)}
$("t-bad").textContent=t.tbad;$("p-bad").textContent=t.pbad;$("t-ok").textContent=t.tok;$("l-pw").textContent=t.pw;$("l-pw2").textContent=t.pw2;$("go").textContent=t.go;
var token=location.pathname.split("/")[2]||"",min=8;
function post(p,b){return fetch(p,{method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify(b)}).then(function(r){return r.json().catch(function(){return{ok:false}}).then(function(j){j._s=r.status;return j})})}
post("/api/invite/peek",{token:token}).then(function(j){
  if(!j.ok){$("bad").classList.remove("hide");return}
  min=j.password_min||8;$("p-ok").innerHTML="";$("p-ok").appendChild(document.createTextNode(t.pok+" "));
  var w=document.createElement("span");w.className="who";w.textContent=j.email;$("p-ok").appendChild(w);$("form").classList.remove("hide");$("pw").focus()});
$("form").onsubmit=function(e){e.preventDefault();var a=$("pw").value,b=$("pw2").value,err=$("err");err.textContent="";
  if(a.length<min){err.textContent=t.short.replace("{n}",min);return}
  if(a!==b){err.textContent=t.mism;return}
  $("go").disabled=true;
  post("/api/invite/accept",{token:token,password:a}).then(function(j){
    if(j.ok){location.replace("/");return}
    $("go").disabled=false;
    if(j._s===404){$("form").classList.add("hide");$("bad").classList.remove("hide");return}
    err.textContent=(j.error&&j.error.message)||t.fail}).catch(function(){$("go").disabled=false;err.textContent=t.fail})};
})();
</script></body></html>
`

func handleInvitePage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.NotFound(w, r)
		return
	}
	lang := os.Getenv("BKN_DRIVE_DEFAULT_LANG")
	if lang != "fr" {
		lang = "en"
	}
	// no-store and no referrer: the address carries the credential
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Robots-Tag", "noindex")
	_, _ = io.WriteString(w, strings.Replace(invitePage, "__LANG__", lang, 1))
}

// inviteGuard: public endpoints that carry a secret share the sign-in rate limit, since
// guessing a token is the same attack as guessing a password.
func inviteGuard(w http.ResponseWriter, r *http.Request) (map[string]any, bool) {
	if r.Method != http.MethodPost || !sameOriginJSON(w, r) {
		if r.Method != http.MethodPost {
			http.NotFound(w, r)
		}
		return nil, false
	}
	if ok, retry := loginByIP.allow(clientIP(r)); !ok {
		tooMany(w, retry, "too many attempts from this address")
		return nil, false
	}
	var body map[string]any
	if json.NewDecoder(io.LimitReader(r.Body, 1<<14)).Decode(&body) != nil {
		writeAPIErr(w, &apiError{Status: 400, Type: "validation_error", Message: "body must be JSON"})
		return nil, false
	}
	return body, true
}

func invalidLink(w http.ResponseWriter) {
	writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": map[string]any{"type": "invalid_link", "message": "this link is not valid"}})
}

func handleInvitePeek(w http.ResponseWriter, r *http.Request) {
	body, ok := inviteGuard(w, r)
	if !ok {
		return
	}
	code, out, err := bkn.CallHook("drive-invite", map[string]any{"token": body["token"]})
	if err != nil {
		writeAPIErr(w, err)
		return
	}
	if code != 200 || out["ok"] != true {
		invalidLink(w)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "email": out["email"], "kind": out["kind"], "password_min": out["password_min"]})
}

func handleInviteAccept(w http.ResponseWriter, r *http.Request) {
	body, ok := inviteGuard(w, r)
	if !ok {
		return
	}
	pw, _ := body["password"].(string)
	code, out, err := bkn.CallHook("drive-invite", map[string]any{"token": body["token"], "password": pw})
	if err != nil {
		writeAPIErr(w, err)
		return
	}
	switch {
	case code == 404:
		invalidLink(w)
		return
	case code == 400: // the password policy: say what the policy is
		msg, _ := out["error"].(string)
		writeAPIErr(w, &apiError{Status: 400, Type: "weak_password", Message: msg})
		return
	case code != 200 || out["ok"] != true:
		writeAPIErr(w, &apiError{Status: 502, Type: "bkn_error", Message: "could not set the password; try again"})
		return
	}
	email, _ := out["email"].(string)
	// The password is set (and every earlier session of the account ended): sign in with it.
	toks, who, lerr := bkn.Login(email, pw)
	if lerr != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "signed_in": false})
		return
	}
	loginByIP.forget(clientIP(r))
	sessions.create(w, r, &session{Email: who, Access: toks.Access, Refresh: toks.Refresh}, true)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "signed_in": true})
}

// ---- for people who own a group: the script decides everything, this only carries it ----

// publicBase is the address people reach this server at, for building links.
func publicBase(r *http.Request) string {
	if v := strings.TrimRight(os.Getenv("BKN_DRIVE_PUBLIC_URL"), "/"); v != "" {
		return v
	}
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	host := r.Host
	if fh := r.Header.Get("X-Forwarded-Host"); fh != "" && isLoopbackAddr(r.RemoteAddr) {
		host = fh
	}
	return scheme + "://" + host
}

func isLoopbackAddr(remote string) bool {
	return strings.HasPrefix(remote, "127.0.0.1:") || strings.HasPrefix(remote, "[::1]:")
}

func handleInvites(w http.ResponseWriter, r *http.Request) {
	sub := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/invites"), "/")
	var input map[string]any
	switch {
	case r.Method == http.MethodGet && sub == "":
		input = map[string]any{"op": "list"}
		if s := r.URL.Query().Get("status"); s != "" {
			input["status"] = s
		}
	case r.Method == http.MethodPost && (sub == "" || sub == "revoke"):
		if !sameOriginJSON(w, r) {
			return
		}
		if json.NewDecoder(io.LimitReader(r.Body, 1<<14)).Decode(&input) != nil || input == nil {
			writeAPIErr(w, &apiError{Status: 400, Type: "validation_error", Message: "body must be JSON"})
			return
		}
		input["op"] = "create"
		if sub == "revoke" {
			input["op"] = "revoke"
		}
		// these are for people, never for the operator-only reset invitations
		delete(input, "reset")
	default:
		http.NotFound(w, r)
		return
	}
	withBkn(w, r, func(token string) error {
		value, err := bkn.RunScript("drive-invite", token, input)
		if err != nil {
			return err
		}
		var out map[string]any
		_ = json.Unmarshal(value, &out)
		if tok, ok := out["token"].(string); ok {
			out["link"] = publicBase(r) + "/invite/" + tok
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, out)
		return nil
	})
}

// handleForgot asks the hook to mail a reset link. The answer is the same whether or not the
// address has an account; the token goes to the mailbox and never back through this server.
func handleForgot(w http.ResponseWriter, r *http.Request) {
	body, ok := inviteGuard(w, r)
	if !ok {
		return
	}
	email, _ := body["email"].(string)
	code, _, err := bkn.CallHook("drive-invite", map[string]any{"op": "forgot", "email": email})
	if err != nil {
		writeAPIErr(w, err)
		return
	}
	if code == http.StatusServiceUnavailable {
		writeAPIErr(w, &apiError{Status: 503, Type: "mail_not_configured", Message: "password reset by email is not set up on this drive"})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handleMembers carries the member-management script: list the groups I own, change a role,
// remove someone. The script decides who may; this only forwards the caller's own session.
func handleMembers(w http.ResponseWriter, r *http.Request) {
	var input map[string]any
	switch r.Method {
	case http.MethodGet:
		input = map[string]any{"op": "list"}
	case http.MethodPost:
		if !sameOriginJSON(w, r) {
			return
		}
		if json.NewDecoder(io.LimitReader(r.Body, 1<<14)).Decode(&input) != nil || input == nil {
			writeAPIErr(w, &apiError{Status: 400, Type: "validation_error", Message: "body must be JSON"})
			return
		}
		if op, _ := input["op"].(string); op != "role" && op != "remove" {
			writeAPIErr(w, &apiError{Status: 400, Type: "validation_error", Message: "op must be role or remove"})
			return
		}
	default:
		http.NotFound(w, r)
		return
	}
	withBkn(w, r, func(token string) error {
		value, err := bkn.RunScript("drive-members", token, input)
		if err != nil {
			return err
		}
		var out map[string]any
		_ = json.Unmarshal(value, &out)
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, out)
		return nil
	})
}
