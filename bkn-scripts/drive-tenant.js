// drive-tenant: set up and inspect tenants. OPERATOR ONLY (bkn's admin token): it is installed
// with the default run access, so a signed-in user cannot call it.
//
// A tenant is one organisation: an org in bkn, one shared group drive owned by the tenant's
// admin, a storage quota, and (optionally) the events service account as a member of the
// group so event galleries can store into it. The tenant's admin account and its invitation
// link are created by the drive-invite script (the CLI runs both in order).
//
//   bkn script run drive-tenant --input '{"op":"create","slug":"acme","name":"Acme","quota_gb":10}'
//   op: create | list | show
//
// create is idempotent: running it again finds the tenant and changes nothing (--dry-run
// style: input.dry_run reports what would be done without writing).
//
// Install: bkn script create drive-tenant --file drive-tenant.js

const TENANTS = "drive/tenants";
const GROUPS = "drive/groups";
const MEMBERS = "drive/group_members";
const POLICY = "drive/policy";
const INVITES = "drive/invites";
const SLUG = /^[a-z0-9][a-z0-9-]{1,40}$/;
const GB = 1073741824;

function fail(error, field) {
  const body = { error: error };
  if (field) body.field = field;
  throw new Error(JSON.stringify(body));
}

function operator() {
  const c = bkn.caller || {};
  if (c.kind !== "admin" && c.kind !== "system") fail("only the operator can manage tenants");
}

function serviceEmail() {
  const v = bkn.kv.get("drive.service_email");
  return v ? String(v).trim().toLowerCase() : "";
}

function orgExists(slug) {
  const all = bkn.auth.orgs();
  for (let i = 0; i < all.length; i++) if (all[i].slug === slug) return true;
  return false;
}

function opCreate(input) {
  const slug = String(input.slug || "").trim().toLowerCase();
  if (!SLUG.test(slug)) fail("slug: 2-41 characters, a-z 0-9 and dashes, starting with a letter or digit", "slug");
  const name = String(input.name || slug).trim().slice(0, 120);
  let quota = 0;
  if (input.quota_gb !== undefined) {
    quota = Number(input.quota_gb);
    if (!isFinite(quota) || quota <= 0 || quota > 100000) fail("quota_gb must be more than 0", "quota_gb");
  }
  const dry = !!input.dry_run;

  const known = bkn.store.get(TENANTS, slug);
  if (known) {
    return { ok: true, existing: true, slug: slug, group: known.group, drive: "group:" + known.group, name: known.name, changed: [] };
  }
  // an org that exists but is not one of ours is somebody else's: never adopt it silently
  if (orgExists(slug)) fail("an organisation called '" + slug + "' already exists and is not a tenant", "slug");

  const svc = serviceEmail();
  const svcUser = svc ? bkn.auth.findUser(svc) : null;
  const changed = ["org " + slug, "group '" + name + "'"];
  if (quota) changed.push("quota " + quota + " GB");
  if (svcUser) changed.push("events service account added to the group");
  if (dry) return { ok: true, dry_run: true, slug: slug, name: name, changed: changed };

  bkn.auth.createOrg(slug, name);
  const gid = bkn.id();
  bkn.store.put(GROUPS, { name: name, org: slug, created_by: "operator", created_at: bkn.now() }, gid);
  if (svcUser) bkn.store.put(MEMBERS, { group: gid, user: svcUser.id, role: "member", added_at: bkn.now() }, gid + ":" + svcUser.id);
  if (quota) bkn.store.put(POLICY, { max_storage_bytes: Math.floor(quota * GB), updated_at: bkn.now(), updated_by: "operator" }, "org:" + slug);
  bkn.store.put(TENANTS, { slug: slug, name: name, group: gid, quota_gb: quota, created_at: bkn.now() }, slug);
  return { ok: true, existing: false, slug: slug, group: gid, drive: "group:" + gid, name: name, changed: changed };
}

function members(t) {
  const out = [];
  const rows = bkn.store.list(MEMBERS, { where: { group: t.group }, limit: 500 });
  for (let i = 0; i < rows.length; i++) {
    const u = bkn.auth.findUser(rows[i].user);
    out.push({ email: u ? u.email : rows[i].user, role: rows[i].role });
  }
  return out;
}

function summary(t) {
  const pending = bkn.store.list(INVITES, { where: { group: t.group, used_at: "", revoked: "" }, limit: 200 })
    .filter(function (r) { return r.expires_at >= new Date().toISOString().slice(0, 19) + "Z"; });
  return { slug: t.slug, name: t.name, group: t.group, quota_gb: t.quota_gb, created_at: t.created_at, pending_invites: pending.length };
}

function opList() {
  const rows = bkn.store.list(TENANTS, { limit: 500 });
  return { ok: true, count: rows.length, tenants: rows.map(summary) };
}

function opShow(input) {
  const slug = String(input.slug || "").trim().toLowerCase();
  const t = bkn.store.get(TENANTS, slug);
  if (!t) fail("no such tenant", "slug");
  const s = summary(t);
  s.members = members(t);
  return { ok: true, tenant: s };
}

function main(input) {
  operator();
  const op = String((input || {}).op || "");
  if (op === "create") return opCreate(input);
  if (op === "list") return opList();
  if (op === "show") return opShow(input);
  fail('unknown op "' + op + '"; try create, list or show', "op");
}
