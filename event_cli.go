package main

import (
	"flag"
	"fmt"
	"time"
)

// handleEvent* is the operator side of event galleries:
//
//	bkn-drive event create spring-fair --title "Spring fair" --delete own --password secret
//	bkn-drive event set spring-fair --delete none --no-password
//	bkn-drive event list
//	bkn-drive event rm spring-fair        (config only; photos stay in the drive)
//
// It edits events.json, which the running server re-reads: no restart.
func handleEventCmd(args []string) {
	if len(args) == 0 {
		die(ExitMissingArg, "missing_argument", "event needs a subcommand: create | set | list | rm",
			"bkn-drive event list")
	}
	st := newEventStore()
	st.reload()
	list := st.all()

	switch args[0] {
	case "list":
		out := []map[string]any{}
		for _, e := range list {
			out = append(out, eventJSON(e))
		}
		emit(map[string]any{"ok": true, "events": out})
	case "rm":
		slug := slugArg(args)
		kept := []*Event{}
		for _, e := range list {
			if e.Slug != slug {
				kept = append(kept, e)
			}
		}
		if len(kept) == len(list) {
			die(ExitPrecondition, "not_found", "no event "+slug, "bkn-drive event list")
		}
		saveOrDie(st, kept)
		emit(map[string]any{"ok": true, "removed": slug, "note": "photos stay in the drive under /events/" + slug})
	case "create", "set":
		slug := slugArg(args)
		var ev *Event
		for _, e := range list {
			if e.Slug == slug {
				ev = e
			}
		}
		if args[0] == "create" {
			if ev != nil {
				die(ExitPrecondition, "exists", "event "+slug+" already exists", "bkn-drive event set "+slug)
			}
			ev = &Event{Slug: slug, Title: slug, View: true, Upload: true, Delete: "own",
				Created: time.Now().UTC().Format(time.RFC3339)}
			list = append(list, ev)
		} else if ev == nil {
			die(ExitPrecondition, "not_found", "no event "+slug, "bkn-drive event create "+slug)
		}
		applyEventFlags(ev, args[2:])
		saveOrDie(st, list)
		emit(map[string]any{"ok": true, "event": eventJSON(ev)})
	default:
		die(ExitUnknownCommand, "unknown_command", fmt.Sprintf("unknown event subcommand %q", args[0]), "bkn-drive event list")
	}
}

func slugArg(args []string) string {
	if len(args) < 2 || !slugRe.MatchString(args[1]) {
		die(ExitMissingArg, "invalid_slug", "give a slug: 2-61 chars, a-z 0-9 and dashes (e.g. spring-fair)",
			"bkn-drive event create spring-fair")
	}
	return args[1]
}

func applyEventFlags(ev *Event, args []string) {
	fs := flag.NewFlagSet("event", flag.ExitOnError)
	title := fs.String("title", "", "page title")
	del := fs.String("delete", "", "none | own | any")
	noView := fs.Bool("no-view", false, "upload-only: visitors cannot see the gallery")
	view := fs.Bool("view", false, "visitors can see the gallery")
	noUpload := fs.Bool("no-upload", false, "gallery is read-only")
	upload := fs.Bool("upload", false, "visitors can upload")
	status := fs.String("status", "", "open | closed (view-only) | archived (link off, files kept)")
	closes := fs.String("closes", "", "YYYY-MM-DD: view-only from that day; 'none' clears it")
	confirm := fs.Int("delete-confirm", 0, "confirmations before a delete: 1 or 2 (default 2)")
	lang := fs.String("lang", "", "default page language: fr | en")
	pw := fs.String("password", "", "require this one shared password")
	noPw := fs.Bool("no-password", false, "remove the password")
	_ = fs.Parse(args)

	if *title != "" {
		ev.Title = *title
	}
	switch *del {
	case "":
	case "none", "own", "any":
		ev.Delete = *del
	default:
		die(ExitMissingArg, "invalid_delete", "--delete must be none, own or any", "--delete own")
	}
	switch *status {
	case "":
	case "open", "closed", "archived":
		ev.Status = *status
	default:
		die(ExitMissingArg, "invalid_status", "--status must be open, closed or archived", "--status closed")
	}
	if *closes == "none" {
		ev.ClosesAt = ""
	} else if *closes != "" {
		if _, err := time.Parse("2006-01-02", *closes); err != nil {
			die(ExitMissingArg, "invalid_date", "--closes must be YYYY-MM-DD (or none)", "--closes 2027-01-15")
		}
		ev.ClosesAt = *closes
	}
	if *confirm != 0 {
		if *confirm != 1 && *confirm != 2 {
			die(ExitMissingArg, "invalid_confirm", "--delete-confirm must be 1 or 2", "--delete-confirm 2")
		}
		ev.Confirm = *confirm
	}
	if *lang != "" {
		if *lang != "fr" && *lang != "en" {
			die(ExitMissingArg, "invalid_lang", "--lang must be fr or en", "--lang fr")
		}
		ev.Lang = *lang
	}
	if *view {
		ev.View = true
	}
	if *noView {
		ev.View = false
	}
	if *upload {
		ev.Upload = true
	}
	if *noUpload {
		ev.Upload = false
	}
	if *noPw {
		ev.setPassword("")
	}
	if *pw != "" {
		ev.setPassword(*pw)
	}
}

func eventJSON(e *Event) map[string]any {
	return map[string]any{
		"slug": e.Slug, "title": e.Title, "view": e.View, "upload": e.Upload,
		"delete": e.Delete, "state": e.state(), "closes_at": e.ClosesAt, "delete_confirm": deleteConfirms(e), "lang": pageLang(e), "password": e.PwHash != "", "path": "/e/" + e.Slug,
	}
}

func saveOrDie(st *eventStore, list []*Event) {
	if err := st.save(list); err != nil {
		die(ExitInternal, "write_failed", "cannot write "+st.path+": "+err.Error(), "check BKN_DRIVE_EVENTS_FILE")
	}
}
