// drive-invite: create, list and revoke invitations, and password-reset invitations.
//
// Runs inside bkn as the CALLER (run-access user), so every rule below is checked against
// who is asking: the operator (bkn's admin token) may do anything; anybody else must own the
// group they invite people into. The account is created here with a random password that
// nobody ever sees: the invited person chooses theirs through the public hook
// (drive-invite-hook.js), so no initial password is stored or sent anywhere.
//
// An invitation is a random 192-bit token. Only its HASH is kept, as the record's id; the
// token itself is returned once, to the person creating the invitation, and cannot be
// recovered.
//
//   bkn script run drive-invite --input '{"op":"create","email":"a@x.org","group":"<id>","role":"member"}'
//   op: create | list | revoke
//
// Install: bkn script create drive-invite --file drive-invite.js --run-access user

const INVITES = "drive/invites";
const MEMBERS = "drive/group_members";
const GROUPS = "drive/groups";

const DEFAULT_DAYS = 7;
const MAX_DAYS = 30;
const MAX_PER_HOUR = 20;
const ROLES = ["owner", "member", "reader"];

function fail(error, field) {
  const body = { error: error };
  if (field) body.field = field;
  throw new Error(JSON.stringify(body));
}

function isOperator(c) { return c.kind === "admin" || c.kind === "system"; }
function idFor(token) { return bkn.crypto.hash(token).slice(0, 32); }
function isoNow() { return new Date().toISOString().slice(0, 19) + "Z"; }

// The events service account must never be invited, reset, or given a password.
function serviceEmail() {
  const v = bkn.kv.get("drive.service_email");
  return v ? String(v).trim().toLowerCase() : "";
}

function normEmail(raw) {
  const e = String(raw || "").trim().toLowerCase();
  if (e.length > 254 || !/^[^@\s]+@[^@\s]+\.[^@\s]+$/.test(e)) fail("that does not look like an email address", "email");
  return e;
}

function ownsGroup(groupId, c) {
  if (isOperator(c)) return true;
  const m = bkn.store.get(MEMBERS, groupId + ":" + c.sub);
  return !!m && m.role === "owner";
}

// ---- mail (Resend). One encrypted kv entry, drive.mail:
//   {"key":"re_...","from":"no-reply@example.org","link_base":"https://drive.example.org","lang":"fr"}
// "api" (default https://api.resend.com/emails) exists so tests can point at a local fake.
function mailConfig() {
  const raw = bkn.kv.get("drive.mail");
  if (!raw) return null;
  try {
    const m = JSON.parse(raw);
    if (!m.key || !m.from || !m.link_base) return null;
    return m;
  } catch (e) { return null; }
}

const TEXT = {
  en: {
    invite: ["You are invited to a shared drive", "Open this link to choose your password and sign in:"],
    reset: ["Reset your password", "Open this link to choose a new password:"],
    foot: "The link works once and expires on"
  },
  fr: {
    invite: ["Vous êtes invité(e) sur un drive partagé", "Ouvrez ce lien pour choisir votre mot de passe et vous connecter :"],
    reset: ["Réinitialiser votre mot de passe", "Ouvrez ce lien pour choisir un nouveau mot de passe :"],
    foot: "Ce lien ne fonctionne qu'une fois et expire le"
  }
};

// Returns true when the provider accepted the message. Never throws: a mail failure must not
// make an invitation or a reset look as if it had not been created.
function sendMail(cfg, to, kind, link, expires) {
  try {
    const t = TEXT[cfg.lang === "fr" ? "fr" : "en"], k = t[kind === "reset" ? "reset" : "invite"];
    const text = k[1] + "\n\n" + link + "\n\n" + t.foot + " " + expires.slice(0, 10) + ".";
    const r = bkn.http.fetch(cfg.api || "https://api.resend.com/emails", {
      method: "POST", timeout_ms: 8000,
      headers: { "Authorization": "Bearer " + cfg.key, "Content-Type": "application/json" },
      body: JSON.stringify({ from: cfg.from, to: [to], subject: k[0], text: text })
    });
    return r.status >= 200 && r.status < 300;
  } catch (e) { return false; }
}

function status(row) {
  if (row.revoked) return "revoked";
  if (row.used_at) return "used";
  if (row.expires_at < isoNow()) return "expired";
  return "pending";
}

function publicRow(id, row) {
  return {
    id: id, email: row.email, kind: row.kind, group: row.group, role: row.role,
    status: status(row), created_at: row.created_at, expires_at: row.expires_at,
    used_at: row.used_at, revoked: row.revoked, created_by: row.created_by
  };
}

function opCreate(input, c) {
  const operator = isOperator(c);
  if (!operator && !c.sub) fail("sign in to invite someone");

  const email = normEmail(input.email);
  if (email === serviceEmail()) fail("that address cannot be invited", "email");

  const kind = input.reset ? "reset" : "invite";
  if (kind === "reset" && !operator) fail("only the operator can issue a password reset");

  let group = String(input.group || ""), org = "";
  if (group) {
    const g = bkn.store.get(GROUPS, group);
    if (!g) fail("no such group", "group");
    if (!ownsGroup(group, c)) fail("only a group owner can invite people to it", "group");
    org = g.org || "";
  } else if (kind === "invite" && !operator) {
    fail("choose the group to invite them to", "group");
  }

  const role = String(input.role || "member");
  if (ROLES.indexOf(role) < 0) fail('role must be "owner", "member" or "reader"', "role");

  const days = input.days === undefined ? DEFAULT_DAYS : Number(input.days);
  if (!isFinite(days) || days <= 0 || days > MAX_DAYS) fail("days must be more than 0 and at most " + MAX_DAYS, "days");
  const expires = new Date(Date.now() + days * 86400000).toISOString().slice(0, 19) + "Z";

  const who = operator ? "operator" : c.sub;
  if (!operator && input.send) {
    // a group owner cannot turn the drive into a mail cannon
    const since = new Date(Date.now() - 3600000).toISOString().slice(0, 19) + "Z";
    const recent = bkn.store.list(INVITES, { where: { created_by: who }, limit: 200 }).filter(function (r) { return r.created_at >= since; });
    if (recent.length >= MAX_PER_HOUR) fail("too many invitations in the last hour; try again later");
  }
  const existing = bkn.auth.findUser(email);
  let user, ownsAccount = false;

  if (kind === "reset") {
    if (!existing) fail("no such account", "email");
    user = existing;
  } else if (existing) {
    // An account created by an invitation nobody has accepted yet may be re-invited, but only
    // by whoever made that invitation: otherwise one tenant could take over another's invite.
    const pending = bkn.store.list(INVITES, { where: { user: existing.id, kind: "invite", used_at: "", revoked: "" }, limit: 20 });
    const mine = pending.filter(function (p) { return p.owns_account && p.created_by === who; });
    if (!pending.length || mine.length !== pending.length) {
      fail("that address already has an account; add them from the members list instead", "email");
    }
    for (let i = 0; i < pending.length; i++) bkn.store.patch(INVITES, pending[i].id, { revoked: bkn.now() });
    user = existing;
    ownsAccount = true;
  } else {
    user = bkn.auth.createUser(email, bkn.crypto.randomHex(16), {
      name: String(input.name || email).slice(0, 120), role: "user"
    });
    ownsAccount = true;
  }

  if (kind === "invite" && group) {
    if (org) {
      // only the operator may make the invited person an admin of the organisation (a tenant's first admin)
      try { bkn.auth.addMember(org, user.id, operator && input.org_admin ? "admin" : "member"); } catch (e) { /* already a member */ }
    }
    bkn.store.put(MEMBERS, { group: group, user: user.id, role: role, added_at: bkn.now() }, group + ":" + user.id);
  }

  const token = bkn.crypto.randomHex(24);
  const id = idFor(token);
  bkn.store.put(INVITES, {
    email: email, user: user.id, kind: kind, group: group, org: org, role: role,
    owns_account: ownsAccount, created_by: who, created_at: bkn.now(), expires_at: expires,
    used_at: "", revoked: ""
  }, id);
  const out = { ok: true, id: id, token: token, email: email, kind: kind, group: group, role: role, expires_at: expires };
  if (input.send) {
    const cfg = mailConfig();
    if (!cfg) { out.emailed = false; out.mail_error = "email delivery is not configured"; }
    else out.emailed = sendMail(cfg, email, kind, cfg.link_base.replace(/\/+$/, "") + "/invite/" + token, expires);
  }
  return out;
}

function opList(input, c) {
  const operator = isOperator(c);
  if (!operator && !c.sub) fail("sign in first");
  const rows = bkn.store.list(INVITES, { limit: 500 });
  const out = [];
  const owned = {};
  for (let i = 0; i < rows.length; i++) {
    const r = rows[i];
    if (!operator) {
      if (!r.group) continue;
      if (owned[r.group] === undefined) owned[r.group] = ownsGroup(r.group, c);
      if (!owned[r.group]) continue;
    }
    const row = publicRow(r.id, r);
    if (input.status && row.status !== input.status) continue;
    out.push(row);
  }
  out.sort(function (a, b) { return a.created_at < b.created_at ? 1 : -1; });
  return { ok: true, count: out.length, invites: out };
}

function opRevoke(input, c) {
  const operator = isOperator(c);
  if (!operator && !c.sub) fail("sign in first");
  const want = String(input.id || "");
  if (want.length < 8) fail("id is required (at least 8 characters)", "id");
  let row = want.length >= 32 ? bkn.store.get(INVITES, want.slice(0, 32)) : null;
  if (!row) {
    const all = bkn.store.list(INVITES, { limit: 500 });
    const hits = all.filter(function (r) { return r.id.indexOf(want) === 0; });
    if (hits.length > 1) fail("that id matches more than one invitation");
    row = hits[0] || null;
  }
  // the same answer whether it does not exist or is not yours
  if (!row || (!operator && !(row.group && ownsGroup(row.group, c)))) fail("no such invitation", "id");
  const st = status(row);
  if (st !== "pending" && st !== "expired") fail("that invitation is already " + st, "id");

  bkn.store.patch(INVITES, row.id, { revoked: bkn.now() });
  // An account that exists only because of this invitation, and was never signed into, goes
  // with it: nobody knows its password, so nobody loses anything.
  let removed = false;
  if (row.kind === "invite" && row.owns_account) {
    if (row.group) bkn.store.delete(MEMBERS, row.group + ":" + row.user);
    try { removed = !!bkn.auth.deleteUser(row.user); } catch (e) { removed = false; }
  }
  return { ok: true, revoked: row.id, account_removed: removed };
}

function main(input) {
  const d = input || {};
  const c = bkn.caller || {};
  if (d.op === "create") return opCreate(d, c);
  if (d.op === "list") return opList(d, c);
  if (d.op === "revoke") return opRevoke(d, c);
  fail('op must be "create", "list" or "revoke"', "op");
}
