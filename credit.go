package main

import (
	"bytes"
	"fmt"
	"io/fs"
	"net/http"
	"os"
)

// An optional credit line in the footer of the app and of event pages, supplied
// by whoever runs the instance -- a link to their organisation, a note, an icon:
//
//	BKN_DRIVE_CREDIT_FILE=/etc/bkn-drive/credit.html
//
// The file is an HTML fragment (trusted: it is the operator's own file, read per
// request so edits need no restart). Without it, footers carry only the link to
// this project.
func creditHTML() string {
	p := os.Getenv("BKN_DRIVE_CREDIT_FILE")
	if p == "" {
		return ""
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[credit] %s unreadable: %v\n", p, err)
		return ""
	}
	return string(raw)
}

// serveApp writes the app shell with the credit fragment dropped into its footer.
func serveApp(w http.ResponseWriter, r *http.Request, ui fs.FS) {
	raw, err := fs.ReadFile(ui, "index.html")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	raw = bytes.Replace(raw, []byte("<!--credit-->"), []byte(creditHTML()), 1)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(raw)
}
