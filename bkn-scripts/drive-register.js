// drive-register: turn a blob that is ALREADY in storage into a drive entry.
//
// drive-upload takes the file as base64 inside a JSON body, and bkn holds that
// body (plus its decoded copy and the JS string) in memory at once: measured at
// ~27x the file size, so a 500MB video needs ~13GB. This script is the other
// half of a streaming path: the caller streams the raw bytes to bkn's
// `POST /v1/files/drive-blobs/<blob>` (admin token, constant memory), then asks
// this script to register it. It re-implements nothing else: same collections,
// same path claims, same quota reservation as drive.js and drive-upload.js.
//
// The size is read from storage, never from the caller. A caller may only
// register a blob named for itself ("user-<sub>-<random>"), and a blob can be
// registered once. On ANY refusal the blob is deleted, so a rejected upload
// does not leave hundreds of megabytes behind.
//
//   bkn script run drive-register --input '{"path":"/events/x","name":"a.mp4",
//     "blob":"user-<sub>-<random>","content_type":"video/mp4"}'
//
// Install (run-access user, like drive):
//   bkn script create drive-register --file drive-register.js --run-access user

const ENTRIES = "drive/entries";
const PATHS = "drive/u-path";
const BLOB_CLAIMS = "drive/u-blob";
const USAGE = "drive/usage";
const POLICY = "drive/policy";
const GROUPS = "drive/groups";
const MEMBERS = "drive/group_members";
const BLOBS = "drive-blobs";

const DEFAULT_MAX_UPLOAD = 1073741824;
const DEFAULT_MAX_STORAGE = 104857600;

function fail(error, field) {
  const body = { error: error };
  if (field) body.field = field;
  throw new Error(JSON.stringify(body));
}

function positive(v) {
  const n = Number(v);
  if (!isFinite(n) || n <= 0) return null;
  return Math.floor(n);
}

function groupsOf(user) {
  const rows = bkn.store.list(MEMBERS, { where: { user: user }, limit: 200 });
  const out = [];
  for (let i = 0; i < rows.length; i++) out.push(rows[i].group);
  return out;
}

function effectiveLimits(sub, c) {
  const chain = ["user:" + sub];
  const gs = groupsOf(sub);
  for (let i = 0; i < gs.length; i++) chain.push("group:" + gs[i]);
  if (c.org) chain.push("org:" + c.org);
  chain.push("global");
  let upload = null, storage = null;
  for (let i = 0; i < chain.length; i++) {
    const p = bkn.store.get(POLICY, chain[i]) || {};
    if (upload === null) upload = positive(p.max_upload_bytes);
    if (storage === null) storage = positive(p.max_storage_bytes);
  }
  return {
    max_upload_bytes: upload === null ? DEFAULT_MAX_UPLOAD : upload,
    max_storage_bytes: storage === null ? DEFAULT_MAX_STORAGE : storage
  };
}

function normalizePath(p) {
  let s = String(p === undefined || p === null ? "/" : p).trim();
  if (s === "") s = "/";
  if (s.charAt(0) !== "/") s = "/" + s;
  const parts = [], raw = s.split("/");
  for (let i = 0; i < raw.length; i++) {
    const seg = raw[i];
    if (seg === "" || seg === ".") continue;
    if (seg === "..") return null;
    parts.push(seg);
  }
  return "/" + parts.join("/");
}

function pathKey(driveKey, parent, name) {
  return bkn.crypto.hash(driveKey + "|" + parent + "|" + name).slice(0, 32);
}

function main(input) {
  const d = input || {};
  const c = bkn.caller || {};
  if (!c.sub) fail("this operation needs a signed-in caller");

  const driveKey = "user:" + c.sub;
  const blob = String(d.blob || "");
  // Only your own blobs: without this, any user could register somebody
  // else's upload under their own name and read it back.
  const prefix = "user-" + c.sub + "-";
  if (blob.indexOf(prefix) !== 0 || blob.length < prefix.length + 8) {
    fail("blob must be named " + prefix + "<random>", "blob");
  }

  const meta = bkn.files.show(BLOBS, blob);
  if (!meta) fail("no uploaded blob named " + blob, "blob");

  // From here on a refusal must also remove the bytes.
  let claimedBlob = false, claimedPath = null, reserved = 0;
  function refuse(message, field) {
    if (reserved > 0) {
      bkn.store.patch(USAGE, driveKey, { used_bytes: { $inc: -reserved }, files: { $inc: -1 } });
    }
    if (claimedPath) bkn.store.delete(PATHS, claimedPath);
    if (claimedBlob) bkn.store.delete(BLOB_CLAIMS, blob);
    bkn.files.delete(BLOBS, blob);
    fail(message, field);
  }

  // A blob may back one entry only: two entries over one blob would let the
  // purge of either delete the other's bytes.
  claimedBlob = bkn.store.putIfAbsent(BLOB_CLAIMS, { blob: blob, drive: driveKey }, blob);
  if (!claimedBlob) fail("that blob is already registered", "blob");

  const parent = normalizePath(d.path);
  if (parent === null) refuse("path segments may not be ..", "path");
  const name = String(d.name || "").trim();
  if (!name || name.indexOf("/") >= 0 || name === "." || name === "..") {
    refuse("name is required and may not contain /", "name");
  }
  if (name.length > 255) refuse("name is longer than 255 characters", "name");

  const size = Number(meta.size) || 0;
  const limits = effectiveLimits(c.sub, c);
  if (size > limits.max_upload_bytes) {
    refuse("file is " + size + " bytes, over the " + limits.max_upload_bytes + " byte per-upload limit");
  }

  if (parent !== "/") {
    const at = parent.lastIndexOf("/");
    const pp = at <= 0 ? "/" : parent.slice(0, at);
    const pn = parent.slice(at + 1);
    if (!bkn.store.get(PATHS, pathKey(driveKey, pp, pn))) {
      refuse("parent folder " + parent + " does not exist", "path");
    }
  }

  const id = bkn.id();
  const key = pathKey(driveKey, parent, name);
  if (!bkn.store.putIfAbsent(PATHS, { drive: driveKey, parent: parent, name: name, entry: id }, key)) {
    refuse((parent === "/" ? "/" + name : parent + "/" + name) + " already exists in " + driveKey);
  }
  claimedPath = key;

  bkn.store.putIfAbsent(USAGE, { used_bytes: 0, files: 0, drive: driveKey }, driveKey);
  const after = bkn.store.patch(USAGE, driveKey, { used_bytes: { $inc: size }, files: { $inc: 1 } });
  reserved = size;
  if (Number(after.used_bytes) > limits.max_storage_bytes) {
    refuse("drive quota exceeded: " + limits.max_storage_bytes + " bytes, " +
           (Number(after.used_bytes) - size) + " already used, " + size + " more requested");
  }

  const ctype = String(d.content_type || meta.content_type || "");
  try {
    bkn.store.put(ENTRIES, {
      drive: driveKey, drive_type: "user", drive_id: c.sub,
      parent_path: parent, name: name, kind: "file",
      blob: blob, size: size, content_type: ctype,
      owner: c.sub, visibility: "private",
      state: "live", deleted: "", path_key: key,
      created_at: bkn.now(), updated_at: bkn.now()
    }, id);
  } catch (e) {
    refuse("registering the file failed: " + e);
  }

  return {
    ok: true,
    entry: { id: id, drive: driveKey, path: parent === "/" ? "/" + name : parent + "/" + name,
             name: name, size: size, content_type: ctype },
    usage: { used_bytes: Number(after.used_bytes), max_storage_bytes: limits.max_storage_bytes }
  };
}
