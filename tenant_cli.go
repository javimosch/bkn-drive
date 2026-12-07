package main

import (
	"encoding/json"
	"flag"
	"os"
	"strings"
)

// bkn-drive tenant create <slug> --name "Acme" --admin boss@acme.org [--quota-gb 10] [--send] [--dry-run]
// bkn-drive tenant list
// bkn-drive tenant show <slug>
//
// The operator's side of multi-tenancy. A tenant is an organisation with one shared group
// drive owned by its admin, a storage quota, and the events service account as a member of
// the group. `create` is idempotent: running it again finds the tenant and changes nothing
// (and, until the admin has accepted, issues a fresh link for them). There is no `delete`:
// removing a tenant's files and accounts is deliberately a manual, looked-at operation.
func handleTenantCmd(args []string) {
	if len(args) == 0 {
		die(ExitMissingArg, "missing_argument", "tenant needs a subcommand: create | list | show", "bkn-drive tenant list")
	}
	switch args[0] {
	case "list":
		emit(runScript("drive-tenant", map[string]any{"op": "list"}))
	case "show":
		if len(args) < 2 {
			die(ExitMissingArg, "missing_argument", "give the tenant's slug", "bkn-drive tenant show acme")
		}
		emit(runScript("drive-tenant", map[string]any{"op": "show", "slug": args[1]}))
	case "create":
		if len(args) < 2 {
			die(ExitMissingArg, "missing_argument", "give the tenant's slug", "bkn-drive tenant create acme --name Acme --admin boss@example.org")
		}
		slug := args[1]
		fs := flag.NewFlagSet("tenant create", flag.ExitOnError)
		name := fs.String("name", "", "display name (default: the slug)")
		admin := fs.String("admin", "", "email of the tenant's first admin (required)")
		quota := fs.Float64("quota-gb", 0, "storage quota for the whole tenant, in GB (default: the instance policy)")
		days := fs.Float64("days", 7, "how long the admin's link works")
		send := fs.Bool("send", false, "also email the admin's link (needs drive.mail configured in bkn)")
		dry := fs.Bool("dry-run", false, "say what would be done, change nothing")
		base := fs.String("url", os.Getenv("BKN_DRIVE_PUBLIC_URL"), "the drive's public address, to print a full link")
		_ = fs.Parse(args[2:])
		if *admin == "" {
			die(ExitMissingArg, "missing_argument", "--admin is required: who runs this tenant?", "bkn-drive tenant create "+slug+" --admin boss@example.org")
		}
		in := map[string]any{"op": "create", "slug": slug, "name": *name, "dry_run": *dry}
		if *quota > 0 {
			in["quota_gb"] = *quota
		}
		out := runScript("drive-tenant", in)
		if *dry {
			emit(out)
			return
		}
		group, _ := out["group"].(string)
		inv, err := runScriptErr("drive-invite", map[string]any{
			"op": "create", "email": *admin, "group": group, "role": "owner", "org_admin": true,
			"days": *days, "name": *name, "send": *send,
		})
		switch {
		case err == nil:
			if tok, ok := inv["token"].(string); ok && *base != "" {
				inv["link"] = strings.TrimRight(*base, "/") + "/invite/" + tok
			}
			out["admin"] = inv
		case strings.Contains(err.Error(), "already has an account"):
			out["admin"] = map[string]any{"ok": true, "note": "that address already has an account; no link issued"}
		default:
			out["admin"] = map[string]any{"ok": false, "error": err.Error()}
			emit(out)
			os.Exit(ExitPrecondition)
		}
		emit(out)
	default:
		die(ExitUnknownCommand, "unknown_command", "unknown tenant subcommand "+args[0], "bkn-drive tenant list")
	}
}

// runScriptErr runs a bkn script as the operator and returns what it returned, or its error.
func runScriptErr(name string, input map[string]any) (map[string]any, error) {
	var res scriptResult
	if err := adminDo("POST", "/v1/script/"+name+"/run", input, &res); err != nil {
		return nil, err
	}
	if res.Run.Status == "error" || !res.OK {
		return nil, &scriptError{unwrapThrow(res.Run.Error)}
	}
	var out map[string]any
	_ = json.Unmarshal(res.Value, &out)
	return out, nil
}

type scriptError struct{ msg string }

func (e *scriptError) Error() string { return e.msg }

func runScript(name string, input map[string]any) map[string]any {
	out, err := runScriptErr(name, input)
	if err != nil {
		die(ExitPrecondition, "refused", err.Error(), "bkn-drive tenant list")
	}
	return out
}
