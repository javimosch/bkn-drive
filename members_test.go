package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func membersOfGroup(t *testing.T, u *itUser, groupID string) ([]map[string]any, bool) {
	t.Helper()
	code, raw := u.get("/api/members")
	if code != 200 {
		t.Fatalf("list members: %d %s", code, raw)
	}
	var out struct {
		Groups []struct {
			ID      string           `json:"id"`
			Members []map[string]any `json:"members"`
		} `json:"groups"`
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatal(err)
	}
	for _, g := range out.Groups {
		if g.ID == groupID {
			return g.Members, true
		}
	}
	return nil, false
}

func roleOf(ms []map[string]any, email string) string {
	for _, m := range ms {
		if m["email"] == email {
			r, _ := m["role"].(string)
			return r
		}
	}
	return ""
}

func TestMembersVisibilityAndPermissions(t *testing.T) {
	e := newITEnv(t)
	a, b := e.tenant("ta"), e.tenant("tb")
	svc := e.newAccount("events-service@example.test")
	e.cli("", "kv", "set", "drive.service_email", svc.email)
	e.cliAddToGroup(a, svc.email, "member")

	ms, ok := membersOfGroup(t, a.admin, gid(a))
	if !ok || roleOf(ms, a.admin.email) != "owner" || roleOf(ms, a.member.email) != "member" || roleOf(ms, a.read.email) != "reader" {
		t.Fatalf("the owner should see the group's people with their roles: %v", ms)
	}
	if roleOf(ms, svc.email) != "" {
		t.Error("the events service account must be invisible")
	}
	if _, ok := membersOfGroup(t, a.admin, gid(b)); ok {
		t.Error("an owner sees ANOTHER tenant's group")
	}
	if _, ok := membersOfGroup(t, a.member, gid(a)); ok {
		t.Error("a plain member sees the management list")
	}

	// change a role
	if code, out := a.admin.post("/api/members", map[string]any{"op": "role", "group": gid(a), "email": a.read.email, "role": "member"}); code != 200 {
		t.Fatalf("owner changes a role: %d %v", code, out)
	}
	ms, _ = membersOfGroup(t, a.admin, gid(a))
	if roleOf(ms, a.read.email) != "member" {
		t.Error("the role did not change")
	}

	denied := map[string]struct {
		who   *itUser
		input map[string]any
	}{
		"a member promoting themself":                  {a.member, map[string]any{"op": "role", "group": gid(a), "email": a.member.email, "role": "owner"}},
		"a member removing someone":                    {a.member, map[string]any{"op": "remove", "group": gid(a), "email": a.read.email}},
		"another tenant's owner changing a role":       {b.admin, map[string]any{"op": "role", "group": gid(a), "email": a.member.email, "role": "reader"}},
		"another tenant's owner removing someone":      {b.admin, map[string]any{"op": "remove", "group": gid(a), "email": a.member.email}},
		"touching the events service account (role)":   {a.admin, map[string]any{"op": "role", "group": gid(a), "email": svc.email, "role": "owner"}},
		"touching the events service account (remove)": {a.admin, map[string]any{"op": "remove", "group": gid(a), "email": svc.email}},
		"someone who is not in the group":              {a.admin, map[string]any{"op": "remove", "group": gid(a), "email": b.member.email}},
		"a role that does not exist":                   {a.admin, map[string]any{"op": "role", "group": gid(a), "email": a.member.email, "role": "root"}},
		"a group that does not exist":                  {a.admin, map[string]any{"op": "remove", "group": "nope", "email": a.member.email}},
		"an operation the API does not offer":          {a.admin, map[string]any{"op": "add", "group": gid(a), "email": "x@example.test"}},
	}
	for name, c := range denied {
		code, out := c.who.post("/api/members", c.input)
		if code == 200 {
			t.Errorf("%s was allowed: %v", name, out)
		}
		if name == "someone who is not in the group" && !strings.Contains(toJSON(out), "not in this group") {
			t.Errorf("the refusal must name the real reason, not a crash: %v", out)
		}
	}
	ms, _ = membersOfGroup(t, a.admin, gid(a))
	if roleOf(ms, a.member.email) != "member" || roleOf(ms, a.read.email) != "member" {
		t.Errorf("a refused request changed something: %v", ms)
	}
	// the service account is still a member, untouched
	if got := e.groupRole(a, svc.email); got != "member" {
		t.Errorf("the service account's membership changed: %q", got)
	}

	// removing a member works and takes their access away
	if code, out := a.admin.post("/api/members", map[string]any{"op": "remove", "group": gid(a), "email": a.member.email}); code != 200 {
		t.Fatalf("remove: %d %v", code, out)
	}
	if code, body := a.member.drive(map[string]any{"op": "ls", "drive": a.drive, "path": "/"}); !refused(code, body) {
		t.Error("a removed member can still read the group's drive")
	}
}

func TestLastOwnerCannotBeRemovedOrDemoted(t *testing.T) {
	e := newITEnv(t)
	a := e.tenant("ta")

	for name, in := range map[string]map[string]any{
		"demoting the last owner": {"op": "role", "group": gid(a), "email": a.admin.email, "role": "member"},
		"removing the last owner": {"op": "remove", "group": gid(a), "email": a.admin.email},
	} {
		code, out := a.admin.post("/api/members", in)
		if code == 200 || !strings.Contains(toJSON(out), "last owner") {
			t.Errorf("%s: %d %v", name, code, out)
		}
	}
	// with a second owner, the first may step down, and then the second is the last
	if code, _ := a.admin.post("/api/members", map[string]any{"op": "role", "group": gid(a), "email": a.member.email, "role": "owner"}); code != 200 {
		t.Fatal("promote a second owner")
	}
	if code, out := a.admin.post("/api/members", map[string]any{"op": "role", "group": gid(a), "email": a.admin.email, "role": "member"}); code != 200 {
		t.Fatalf("an owner may step down when another owner exists: %d %v", code, out)
	}
	if code, out := a.member.post("/api/members", map[string]any{"op": "remove", "group": gid(a), "email": a.member.email}); code == 200 {
		t.Errorf("the remaining owner removed themself: %v", out)
	}
}

// the operator (bkn's admin token) may manage any group, but the guards still hold
func TestOperatorManagesAnyGroupWithTheSameGuards(t *testing.T) {
	e := newITEnv(t)
	a := e.tenant("ta")
	if code, out := e.scriptAs(e.admin, "drive-members", map[string]any{"op": "role", "group": gid(a), "email": a.read.email, "role": "member"}); code != 200 {
		t.Errorf("operator role change: %d %v", code, out)
	}
	if code, out := e.scriptAs(e.admin, "drive-members", map[string]any{"op": "remove", "group": gid(a), "email": a.admin.email}); code == 200 || !strings.Contains(toJSON(out), "last owner") {
		t.Errorf("the last-owner guard must hold for the operator too: %d %v", code, out)
	}
}

func (e *itEnv) cliAddToGroup(tn *itTenant, email, role string) {
	e.t.Helper()
	tok, _ := e.bknLogin(tn.admin.email, tn.admin.pw)
	e.userRun(tok, map[string]any{"op": "group-add", "group": gid(tn), "user": email, "role": role})
}

// groupRole reads a membership straight from bkn's store, bypassing every API under test.
func (e *itEnv) groupRole(tn *itTenant, email string) string {
	e.t.Helper()
	u := e.cli("", "auth", "user", "show", email)
	var user struct {
		User struct {
			ID string `json:"id"`
		} `json:"user"`
		ID string `json:"id"`
	}
	_ = json.Unmarshal([]byte(u), &user)
	id := user.User.ID
	if id == "" {
		id = user.ID
	}
	out := e.cli("", "store", "get", "drive/group_members", gid(tn)+":"+id)
	var doc struct {
		Role string `json:"role"`
		Doc  struct {
			Role string `json:"role"`
		} `json:"doc"`
		Record struct {
			Role string `json:"role"`
		} `json:"record"`
	}
	_ = json.Unmarshal([]byte(out), &doc)
	for _, r := range []string{doc.Role, doc.Doc.Role, doc.Record.Role} {
		if r != "" {
			return r
		}
	}
	e.t.Logf("could not read the membership: %s", out)
	return ""
}
