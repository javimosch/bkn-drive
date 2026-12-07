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

// Forgot password. The answer is ALWAYS the same, whether or not the address has an account,
// and an unknown address does comparable work (one outbound call), so neither the reply nor
// its timing says which addresses exist. One request per address per 10 minutes; the link
// lasts one hour; the token only ever goes to the mailbox, never back to the caller.
const FORGOT = "drive/forgot";
const FORGOT_COOLDOWN_S = 600;
const RESET_HOURS = 1;
const FORGOT_OK = reply(200, { ok: true });

function forgot(body) {
  const cfg = mailConfig();
  if (!cfg) return reply(503, { ok: false, error: "email is not set up on this drive; ask its administrator" });
  const email = String(body.email || "").trim().toLowerCase();
  if (email.length > 254 || !/^[^@\s]+@[^@\s]+\.[^@\s]+$/.test(email)) return FORGOT_OK;

  const key = bkn.crypto.hash("forgot:" + email).slice(0, 32);
  const last = bkn.store.get(FORGOT, key);
  const cutoff = new Date(Date.now() - FORGOT_COOLDOWN_S * 1000).toISOString().slice(0, 19) + "Z";
  if (last && last.at > cutoff) return FORGOT_OK;
  bkn.store.put(FORGOT, { at: isoNow() }, key);

  const user = bkn.auth.findUser(email);
  if (!user || email === serviceEmail()) {
    try { bkn.http.fetch((cfg.api || "https://api.resend.com/emails").replace(/\/[^\/]*$/, "/"), { method: "GET", timeout_ms: 8000 }); } catch (e) { /* only the work matters */ }
    return FORGOT_OK;
  }
  const token = bkn.crypto.randomHex(24);
  const expires = new Date(Date.now() + RESET_HOURS * 3600000).toISOString().slice(0, 19) + "Z";
  bkn.store.put(INVITES, {
    email: email, user: user.id, kind: "reset", group: "", org: "", role: "member",
    owns_account: false, created_by: "self", created_at: bkn.now(), expires_at: expires,
    used_at: "", revoked: ""
  }, bkn.crypto.hash(token).slice(0, 32));
  sendMail(cfg, email, "reset", cfg.link_base.replace(/\/+$/, "") + "/invite/" + token, expires);
  return FORGOT_OK;
}

function main(d) {
  if (d.method !== "POST") return reply(405, { ok: false, error: "post a token" });
  let body;
  try { body = JSON.parse(d.body || "{}"); } catch (e) { return reply(400, { ok: false, error: "body must be JSON" }); }

  if (body.op === "forgot") return forgot(body);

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
