package main

import (
	"encoding/json"
	"flag"
	"os"
	"strings"
)

// bkn-drive invite create --email a@x.org --group <id> [--role member] [--days 7] [--reset]
// bkn-drive invite list [--status pending]
// bkn-drive invite revoke <id>
//
// The operator's side of invitations. It uses bkn's admin token (BKN_DRIVE_ADMIN_TOKEN_FILE),
// so it may invite into any group and issue password resets; the web server cannot.
func handleInviteCmd(args []string) {
	if len(args) == 0 {
		die(ExitMissingArg, "missing_argument", "invite needs a subcommand: create | list | revoke", "bkn-drive invite list")
	}
	switch args[0] {
	case "create":
		fs := flag.NewFlagSet("invite create", flag.ExitOnError)
		email := fs.String("email", "", "who to invite (required)")
		group := fs.String("group", "", "group id to add them to (a group drive)")
		role := fs.String("role", "member", "owner | member | reader")
		days := fs.Float64("days", 7, "how long the link works")
		name := fs.String("name", "", "display name for a new account")
		send := fs.Bool("send", false, "also email the link (needs drive.mail configured in bkn)")
		reset := fs.Bool("reset", false, "a password reset for an EXISTING account (the operator only)")
		base := fs.String("url", os.Getenv("BKN_DRIVE_PUBLIC_URL"), "the drive's public address, to print a full link")
		_ = fs.Parse(args[1:])
		if *email == "" {
			die(ExitMissingArg, "missing_argument", "--email is required", "bkn-drive invite create --email a@example.org --group <id>")
		}
		input := map[string]any{"op": "create", "email": *email, "group": *group, "role": *role, "days": *days, "name": *name}
		if *reset {
			input["reset"] = true
		}
		if *send {
			input["send"] = true
		}
		out := runInviteScript(input)
		if tok, ok := out["token"].(string); ok {
			if *base != "" {
				out["link"] = strings.TrimRight(*base, "/") + "/invite/" + tok
			} else {
				out["link_path"] = "/invite/" + tok
			}
			out["note"] = "the link is shown once and cannot be recovered; send it only to the person"
		}
		emit(out)
	case "list":
		fs := flag.NewFlagSet("invite list", flag.ExitOnError)
		status := fs.String("status", "", "pending | used | expired | revoked")
		_ = fs.Parse(args[1:])
		input := map[string]any{"op": "list"}
		if *status != "" {
			input["status"] = *status
		}
		emit(runInviteScript(input))
	case "revoke":
		if len(args) < 2 {
			die(ExitMissingArg, "missing_argument", "invite revoke needs an id (from invite list)", "bkn-drive invite list")
		}
		emit(runInviteScript(map[string]any{"op": "revoke", "id": args[1]}))
	default:
		die(ExitUnknownCommand, "unknown_command", "unknown invite subcommand "+args[0], "bkn-drive invite list")
	}
}

func runInviteScript(input map[string]any) map[string]any {
	var res scriptResult
	if err := adminDo("POST", "/v1/script/drive-invite/run", input, &res); err != nil {
		die(ExitExternal, "invite_error", err.Error(), "check BKN_URL and BKN_DRIVE_ADMIN_TOKEN_FILE, and that deploy/install-scripts.sh has been run")
	}
	if res.Run.Status == "error" || !res.OK {
		die(ExitPrecondition, "invite_refused", unwrapThrow(res.Run.Error), "bkn-drive invite list")
	}
	var out map[string]any
	_ = json.Unmarshal(res.Value, &out)
	return out
}
