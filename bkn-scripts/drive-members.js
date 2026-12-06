// drive-members: who is in the groups I own, and change or remove them.
//
// Runs as the CALLER (run-access user): the operator may manage any group, anybody else only
// groups they own. Rules enforced here, inside bkn, whatever calls it:
//   - the last owner of a group can be neither demoted nor removed (a group nobody can manage);
//   - the events service account is invisible and untouchable (event galleries depend on it);
//   - the target must already be a member (adding people is what invitations are for).
//
//   op: list | role {group,email,role} | remove {group,email}
//
// Install: bkn script create drive-members --file drive-members.js --run-access user

const GROUPS = "drive/groups";
const MEMBERS = "drive/group_members";
const ROLES = ["owner", "member", "reader"];

function fail(error, field) {
  const body = { error: error };
  if (field) body.field = field;
  throw new Error(JSON.stringify(body));
}

function isOperator(c) { return c.kind === "admin" || c.kind === "system"; }

function serviceId() {
  const v = bkn.kv.get("drive.service_email");
  const u = v ? bkn.auth.findUser(String(v).trim().toLowerCase()) : null;
  return u ? u.id : "";
}

function membersOf(gid) { return bkn.store.list(MEMBERS, { where: { group: gid }, limit: 1000 }); }

function mustOwn(gid, c) {
  const g = bkn.store.get(GROUPS, gid);
  if (!g) fail("no such group", "group");
  if (isOperator(c)) return g;
  const m = bkn.store.get(MEMBERS, gid + ":" + c.sub);
  if (!m || m.role !== "owner") fail("only a group owner can manage its members", "group");
  return g;
}

function target(gid, emailRaw, c) {
  const email = String(emailRaw || "").trim().toLowerCase();
  const user = email ? bkn.auth.findUser(email) : null;
  if (!user || user.id === serviceId()) fail("that person is not in this group", "email");
  const row = bkn.store.get(MEMBERS, gid + ":" + user.id);
  if (!row) fail("that person is not in this group", "email");
  return { user: user, row: row };
}

function otherOwners(gid, userId) {
  return membersOf(gid).filter(function (m) { return m.role === "owner" && m.user !== userId; }).length;
}

function opList(input, c) {
  const svc = serviceId();
  let gids = [];
  if (isOperator(c)) {
    gids = bkn.store.list(GROUPS, { limit: 500 }).map(function (g) { return g.id; });
  } else {
    gids = bkn.store.list(MEMBERS, { where: { user: c.sub, role: "owner" }, limit: 500 }).map(function (m) { return m.group; });
  }
  const out = [];
  for (let i = 0; i < gids.length; i++) {
    const g = bkn.store.get(GROUPS, gids[i]);
    if (!g) continue;
    const people = [];
    const rows = membersOf(gids[i]);
    for (let j = 0; j < rows.length; j++) {
      if (rows[j].user === svc) continue;
      const u = bkn.auth.findUser(rows[j].user);
      people.push({ email: u ? u.email : rows[j].user, name: u ? u.name : "", role: rows[j].role, you: rows[j].user === c.sub });
    }
    people.sort(function (a, b) { return a.email < b.email ? -1 : 1; });
    out.push({ id: gids[i], name: g.name, org: g.org, drive: "group:" + gids[i], members: people });
  }
  return { ok: true, groups: out };
}

function opRole(input, c) {
  const gid = String(input.group || "");
  mustOwn(gid, c);
  const role = String(input.role || "");
  if (ROLES.indexOf(role) < 0) fail('role must be "owner", "member" or "reader"', "role");
  const t = target(gid, input.email, c);
  if (t.row.role === "owner" && role !== "owner" && otherOwners(gid, t.user.id) === 0) {
    fail("this is the last owner: make someone else an owner first", "role");
  }
  bkn.store.patch(MEMBERS, gid + ":" + t.user.id, { role: role });
  return { ok: true, email: t.user.email, role: role };
}

function opRemove(input, c) {
  const gid = String(input.group || "");
  mustOwn(gid, c);
  const t = target(gid, input.email, c);
  if (t.row.role === "owner" && otherOwners(gid, t.user.id) === 0) {
    fail("this is the last owner: make someone else an owner first", "email");
  }
  bkn.store.delete(MEMBERS, gid + ":" + t.user.id);
  return { ok: true, email: t.user.email, removed: true };
}

function main(input) {
  const c = bkn.caller || {};
  if (!isOperator(c) && !c.sub) fail("sign in first");
  const d = input || {};
  if (d.op === "list") return opList(d, c);
  if (d.op === "role") return opRole(d, c);
  if (d.op === "remove") return opRemove(d, c);
  fail('unknown op; try list, role or remove', "op");
}
