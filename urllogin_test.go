package main

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDecodeURLCreds(t *testing.T) {
	want := func(in, e, p string) {
		t.Helper()
		ge, gp, ok := decodeURLCreds(in)
		if !ok || ge != e || gp != p {
			t.Errorf("decode(%q) = %q,%q,%v want %q,%q", in, ge, gp, ok, e, p)
		}
	}
	plain := "a@b.org:pa:ss/w+rd"
	want(base64.StdEncoding.EncodeToString([]byte(plain)), "a@b.org", "pa:ss/w+rd")    // standard, padded
	want(base64.RawStdEncoding.EncodeToString([]byte(plain)), "a@b.org", "pa:ss/w+rd") // standard, unpadded
	want(base64.URLEncoding.EncodeToString([]byte(plain)), "a@b.org", "pa:ss/w+rd")    // url-safe, padded
	want(base64.RawURLEncoding.EncodeToString([]byte(plain)), "a@b.org", "pa:ss/w+rd") // url-safe, unpadded
	// a "+" that came through a query string as a space
	std := base64.StdEncoding.EncodeToString([]byte("sé@x.org:>>>???"))
	want(std, "sé@x.org", ">>>???")
	for _, bad := range []string{"", "!!!", base64.StdEncoding.EncodeToString([]byte("no-colon")),
		base64.StdEncoding.EncodeToString([]byte(":nopass")), base64.StdEncoding.EncodeToString([]byte("noemail:"))} {
		if _, _, ok := decodeURLCreds(bad); ok && bad != "" {
			t.Errorf("%q must not decode", bad)
		}
	}
}

func TestURLLoginIsOffByDefaultAndSafe(t *testing.T) {
	passthrough := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("NEXT")) })
	h := handleURLLogin(passthrough)
	link := "/?c=" + base64.RawURLEncoding.EncodeToString([]byte("a@b.org:secret"))
	do := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h(rec, httptest.NewRequest("GET", path, nil))
		return rec
	}
	bkn = nil // any attempt to reach bkn would panic: nothing below may get that far

	t.Setenv("BKN_DRIVE_URL_LOGIN", "")
	if rec := do(link); rec.Body.String() != "NEXT" {
		t.Error("off by default: the link must be ignored")
	}

	t.Setenv("BKN_DRIVE_URL_LOGIN", "1")
	t.Setenv("BKN_DRIVE_EVENT_EMAIL", "events@b.org")
	loginByIP.reset()
	loginByAccount.reset()
	svcLink := "/?c=" + base64.RawURLEncoding.EncodeToString([]byte("events@b.org:whatever"))
	rec := do(svcLink)
	if rec.Code != 302 || rec.Header().Get("Location") != "/login" {
		t.Errorf("service account via link: %d -> %q", rec.Code, rec.Header().Get("Location"))
	}
	if rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Error("the response must not be cached or leak a referrer")
	}
	if rec := do("/?c=!!!"); rec.Code != 302 || rec.Header().Get("Location") != "/login" {
		t.Errorf("garbage: %d", rec.Code)
	}
	if rec := do("/api/me?c=" + base64.RawURLEncoding.EncodeToString([]byte("a@b.org:x"))); rec.Body.String() != "NEXT" {
		t.Error("only / and /login take the link")
	}
}
