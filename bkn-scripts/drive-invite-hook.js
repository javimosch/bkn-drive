// drive-invite-hook: the PUBLIC side of an invitation. Opening an invite link lands here.
//
//   POST /v1/hooks/drive-invite   { "token": "...", "password": "..." }
//
// Without a password it only answers "who is this for" (so the page can greet them); with one
// it sets the account's password. The token is the whole credential: it is hashed to find the
// record, and every failure answers identically, so a wrong, expired, used or revoked token
// cannot be told apart from one that never existed.
//
// Public by necessity, so the hook's rate limit is load-bearing.
//
// Install:
//   bkn script create drive-invite-hook --file drive-invite-hook.js
//   bkn hooks create drive-invite --script drive-invite-hook --max-bytes 4096 --rate-limit 30

const INVITES = "drive/invites";
const CLAIMS = "drive/invite-claims";
const MAX_PASSWORD = 256;
const BKN_FLOOR = 8; // bkn refuses shorter passwords whatever we say

function reply(status, body) { return { status: status, body: body }; }
const NOPE = reply(404, { ok: false, error: "this link is not valid" });

function isoNow() { return new Date().toISOString().slice(0, 19) + "Z"; }

function minPassword() {
  let min = BKN_FLOOR;
  try {
    const raw = bkn.kv.get("drive.config");
    if (raw) {
      const n = Number(JSON.parse(raw).password_min);
      if (isFinite(n) && n > min) min = Math.floor(n);
    }
  } catch (e) { /* a broken policy entry must not weaken the floor */ }
  return min;
}

function serviceEmail() {
  const v = bkn.kv.get("drive.service_email");
  return v ? String(v).trim().toLowerCase() : "";
}

function main(d) {
  if (d.method !== "POST") return reply(405, { ok: false, error: "post a token" });
  let body;
  try { body = JSON.parse(d.body || "{}"); } catch (e) { return reply(400, { ok: false, error: "body must be JSON" }); }

  const token = String(body.token || "");
  if (token.length < 32 || token.length > 128) return NOPE;
  const id = bkn.crypto.hash(token).slice(0, 32);
  const inv = bkn.store.get(INVITES, id);
  if (!inv || inv.revoked || inv.used_at || inv.expires_at < isoNow()) return NOPE;
  const user = bkn.auth.findUser(inv.user);
  if (!user || String(user.email).toLowerCase() === serviceEmail()) return NOPE;

  const min = minPassword();
  if (body.password === undefined) {
    return reply(200, { ok: true, email: inv.email, kind: inv.kind, expires_at: inv.expires_at, password_min: min });
  }

  const pw = String(body.password);
  if (pw.length < min) return reply(400, { ok: false, error: "the password needs at least " + min + " characters", password_min: min });
  if (pw.length > MAX_PASSWORD) return reply(400, { ok: false, error: "the password is limited to " + MAX_PASSWORD + " characters" });
  if (pw.toLowerCase() === inv.email) return reply(400, { ok: false, error: "the password cannot be your email address" });

  // single use: the claim is atomic, so two requests cannot both win
  if (!bkn.store.putIfAbsent(CLAIMS, { at: bkn.now() }, id)) return NOPE;
  try {
    bkn.auth.updateUser(user.id, { password: pw }); // also ends every existing session of the account
  } catch (e) {
    bkn.store.delete(CLAIMS, id); // do not burn the invitation over a failure that is not the person's fault
    return reply(500, { ok: false, error: "could not set the password; try again" });
  }
  bkn.store.patch(INVITES, id, { used_at: bkn.now() });
  return reply(200, { ok: true, email: inv.email, kind: inv.kind });
}
