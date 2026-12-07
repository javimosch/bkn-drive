package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func (e *itEnv) tenantScript(input map[string]any) (int, map[string]any) {
	return e.scriptAs(e.admin, "drive-tenant", input)
}

func TestTenantCreateIsIdempotentAndComplete(t *testing.T) {
	e := newITEnv(t)
	adminTokenFile(t, e)
	svc := e.newAccount("events-service@example.test")
	e.cli("", "kv", "set", "drive.service_email", svc.email)

	// dry run changes nothing
	code, dry := e.tenantScript(map[string]any{"op": "create", "slug": "acme", "name": "Acme", "quota_gb": 2, "dry_run": true})
	if code != 200 || dry["dry_run"] != true {
		t.Fatalf("dry run: %d %v", code, dry)
	}
	if _, out := e.tenantScript(map[string]any{"op": "list"}); out["count"] != float64(0) {
		t.Errorf("a dry run created something: %v", out)
	}

	code, out := e.tenantScript(map[string]any{"op": "create", "slug": "acme", "name": "Acme", "quota_gb": 2})
	if code != 200 || out["existing"] != false || out["group"] == nil {
		t.Fatalf("create: %d %v", code, out)
	}
	gidv := out["group"].(string)

	// again: found, nothing duplicated, same group
	_, again := e.tenantScript(map[string]any{"op": "create", "slug": "acme", "name": "Other name"})
	if again["existing"] != true || again["group"] != gidv {
		t.Errorf("re-running must find the tenant: %v", again)
	}

	// the admin is invited as owner and org admin, through the same script the CLI uses
	_, inv := e.operator(map[string]any{"op": "create", "email": "boss@acme.test", "group": gidv, "role": "owner", "org_admin": true})
	if inv["ok"] != true {
		t.Fatalf("admin invite: %v", inv)
	}
	if code, _, _ := e.accept(inv["token"].(string), "boss-password-123"); code != 200 {
		t.Fatalf("accept: %d", code)
	}
	boss := &itUser{e: e, email: "boss@acme.test", pw: "boss-password-123"}
	boss.web()
	// the new admin runs the tenant: files in the group drive, and invites into it
	if code, body := boss.drive(map[string]any{"op": "mkdir", "drive": "group:" + gidv, "path": "/", "name": "docs"}); refused(code, body) {
		t.Errorf("the tenant admin cannot write to the tenant's drive: %d %v", code, body)
	}
	if code, out := boss.post("/api/invites", map[string]any{"email": "staff@acme.test", "group": gidv}); code != 200 {
		t.Errorf("the tenant admin cannot invite: %d %v", code, out)
	}

	_, show := e.tenantScript(map[string]any{"op": "show", "slug": "acme"})
	body := toJSON(show)
	for _, want := range []string{"boss@acme.test", svc.email, `"quota_gb":2`} {
		if !strings.Contains(body, want) {
			t.Errorf("show lacks %s: %s", want, body)
		}
	}
	if show["tenant"].(map[string]any)["pending_invites"] != float64(1) {
		t.Errorf("one pending invitation (staff) expected: %s", body)
	}
	// the quota policy is in force for the org
	if pol := e.adminRun(map[string]any{"op": "policy-get"}); !strings.Contains(toJSON(pol), "org:acme") {
		t.Errorf("no quota policy for the org: %v", pol)
	}
}

func TestTenantRefusals(t *testing.T) {
	e := newITEnv(t)
	a := e.tenant("ta") // an organisation that was NOT made by tenant create

	for name, in := range map[string]map[string]any{
		"an existing org that is not a tenant": {"op": "create", "slug": "ta"},
		"a bad slug":                           {"op": "create", "slug": "Bad Slug!"},
		"a negative quota":                     {"op": "create", "slug": "okslug", "quota_gb": -1},
		"an unknown op":                        {"op": "delete", "slug": "ta"},
		"showing a missing tenant":             {"op": "show", "slug": "nope"},
	} {
		if code, out := e.tenantScript(in); code == 200 {
			t.Errorf("%s was accepted: %v", name, out)
		} else if name == "an existing org that is not a tenant" && !strings.Contains(toJSON(out), "is not a tenant") {
			t.Errorf("the refusal must come from the tenant check, not a side effect: %v", out)
		}
	}
	// nobody but the operator may call it, whatever their role in a group
	tok, _ := e.bknLogin(a.admin.email, a.admin.pw)
	for _, op := range []map[string]any{{"op": "list"}, {"op": "create", "slug": "mine"}, {"op": "show", "slug": "ta"}} {
		if code, out := e.scriptAs(tok, "drive-tenant", op); code == 200 || !strings.Contains(toJSON(out), "only the operator") {
			t.Errorf("a tenant admin ran drive-tenant %v (or was refused by something else): %d %v", op["op"], code, out)
		}
	}
	// and a group owner cannot make themselves an org admin by passing org_admin
	_, inv := a.admin.post("/api/invites", map[string]any{"email": "sneaky@example.test", "group": gid(a), "role": "owner", "org_admin": true})
	if inv["ok"] != true {
		t.Fatalf("setup: %v", inv)
	}
	if code, _, _ := e.accept(inv["token"].(string), "sneaky-password-1"); code != 200 {
		t.Fatal("accept")
	}
	var list struct {
		Members []struct {
			Email string `json:"user_email"`
			Role  string `json:"role"`
		} `json:"members"`
	}
	if err := json.Unmarshal([]byte(e.cli("", "auth", "member", "list", "ta")), &list); err != nil {
		t.Fatal(err)
	}
	seen := false
	for _, m := range list.Members {
		if m.Email == "sneaky@example.test" {
			seen = true
			if m.Role == "admin" {
				t.Error("a group owner made a new account an ORG ADMIN")
			}
		}
	}
	if !seen {
		t.Error("setup: the invited account is not in the org")
	}
}
