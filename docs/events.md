# Event galleries

A public page where people at an event view, upload and (optionally) delete
photos and videos, with no account: `https://drive.example.org/e/spring-fair`.

## How it works

The server signs in once as a service account (the drive owner) and acts for
visitors **only** inside `/events/<slug>`, through four operations: list,
upload, delete, read a file. Visitors never receive a token or a drive path.
The owner sees everything in the normal drive UI; deleted files go to the
drive bin and can be restored.

## Manage events (no restart needed)

```sh
bkn-drive event create spring-fair --title "Spring fair" --delete own --password secret
bkn-drive event set spring-fair --delete none          # none | own | any
bkn-drive event set spring-fair --no-view              # upload-only
bkn-drive event set spring-fair --no-password
bkn-drive event list
bkn-drive event rm spring-fair                         # settings only; files stay in the drive
```

| flag | meaning |
|---|---|
| `--view` / `--no-view` | visitors can / cannot see the gallery (default view) |
| `--upload` / `--no-upload` | visitors can / cannot add files (default upload) |
| `--delete none\|own\|any` | nobody / uploader only (cookie) / anyone (default own) |
| `--delete-confirm 1\|2` | how many times the page asks before deleting (default 2). A guard against fat fingers, enforced by the page; who may delete is `--delete` |
| `--status open\|closed\|archived` | open = normal; closed = view-only (no uploads, no deleting); archived = the link is switched off (404), files kept |
| `--closes YYYY-MM-DD\|none` | closes the event by itself, from the start of that day (UTC) |
| `--password X` | one shared password for the page (opt-in) |
| `--lang fr\|en` | default page language (instance default `BKN_DRIVE_DEFAULT_LANG`, else en); visitors can switch on the page |

## Why uploads stream

bkn's `drive-upload` hook takes the file as base64 inside JSON and holds it in
memory ~27 times over (100MB -> 2.8GB, 480MB -> 8.8GB). With
`BKN_DRIVE_EVENT_ADMIN_TOKEN_FILE` set, files are instead streamed raw to bkn's
`POST /v1/files/drive-blobs/<blob>` and registered by the `drive-register`
script (`bkn-scripts/drive-register.js`): 480MB takes 5s and ~1.2GB peak in bkn,
9MB in bkn-drive. The token is held only for that call; the visitor never sees it.

Anything refused (quota, size, bad name) deletes the uploaded blob again.

## Setup

See `deploy/setup-events.sh` (bkn side) and `.env.example` (bkn-drive side).
Gotcha: re-running `bkn files ns create` regenerates the signing key.

## The page

Mobile-first, one self-contained document. English by default; set
`BKN_DRIVE_DEFAULT_LANG=fr` for an instance, or `--lang fr|en` per event. A FR/EN
switch is remembered per visitor. Files can be dragged onto the
page from anywhere, or added with the button; anything that is not a photo or
video is skipped with a message. The footer links to this repository, back to the
base URL (`BKN_DRIVE_PORTAL_LABEL`), and carries the optional
`BKN_DRIVE_CREDIT_FILE` fragment.

Set `BKN_DRIVE_EVENTS_ONLY=1` to serve only `/e/*` on a hostname (hides the
drive login); leave it unset to keep the normal drive UI at `/`.

## Reports and the audit trail

Two optional integrations, both off unless configured:

| env | does |
|---|---|
| `VIGIE_URL` + `VIGIE_SITE` | reports `upload`, `upload_failed`, `delete_attempt` and `feedback_sent` events to a vigie instance |
| `BKN_DRIVE_FEEDBACK_URL` | shows "Report a problem" in the page footer and relays the note to a shared feedback inbox ([cli-feedback-spec](https://github.com/javimosch/cli-feedback-spec)); at most 5 reports per address per hour |

## Delete attempts (vigie)

With `delete` set to `none` the delete button is still shown. Pressing it warns
("deleting is disabled; the attempt will be reported to the organisers") and,
if the visitor continues, the server refuses and reports a `delete_attempt`
event to a [vigie](https://github.com/javimosch/vigie) instance. Allowed deletes
and denied ones under `own` are reported too, with `allowed: true|false`.

```sh
VIGIE_URL=https://vigie.example.org
VIGIE_SITE=drive.example.org         # register first: vigie site add drive.example.org
vigie stats events --site drive.example.org --since 7d
vigie stats event-props --site drive.example.org --name delete_attempt
```

`upload` events carry `event`, `file`, `type`, `kind` (image/video) and `bytes`;
`upload_failed` carries the refusal reason.

Reports are best-effort (async, 3s timeout, never block a request). The
visitor's user agent and address are forwarded so vigie can group and place
them; vigie hashes the address daily and never stores it. A warning is logged
if vigie answers an error, e.g. when the site is not registered.

## Quota and progress

The storage quota (`max_storage_bytes`, set with the drive's `policy-set`) belongs
to the **drive account**, so every event shares it. The page shows it as
"used / quota" plus the event's own file count and size (`GET /e/<slug>/api/usage`).
Binned files still count until purged; delete them for good from the drive UI
(or purge from the bin) to get the space back.

While uploading, the page shows one overall progress for the batch (files done /
total, bytes, percent, estimated time left and current speed) and a row per file
in flight. The estimate uses the last ~6 seconds, so it follows the connection.

## Big files and slow connections

Files over 8MB are sent in chunks (`api/upload/init`, `chunk`, `status`, `finish`)
instead of one long request. Reason: Traefik v3 cuts any request that takes more
than 60s to read by default, so a 250MB video on a mobile connection never made
it (the browser saw progress jump to 100% and then fail). The page sizes each chunk
to take about 20s at the speed it just measured, retries a failed chunk from the
offset the server reports (up to 8 times with backoff), and the server assembles
the file in `BKN_DRIVE_EVENT_TMP_DIR` before streaming it to bkn. Unfinished
uploads are removed after 3 hours. No proxy change is needed.

## Deleting from the event page

With `--delete any` (or `own`) the lightbox shows a Delete button. By default it
asks twice, in an in-page dialog: first "Delete this file for everyone?", then a
last confirmation in red. Deleted files go to the drive's bin (30 days) and can
be restored by the owner. This applies to the event page only; the drive UI has
its own rules. Every delete is reported to vigie as `delete_attempt` with
`allowed: true`.

## The Events view (in the app)

Set `BKN_DRIVE_SUPERADMIN=you@example.org` (one address: the instance operator) and that account gets an
**Events** entry in the sidebar: every event with its link (copy / open), state, settings,
file count and size; **New event**, **Edit**, **Close / Reopen**, **Archive / Restore**,
and **Delete** (type the link name to confirm; optionally moves the photos to the bin).
The same settings as the CLI, including visibility, upload and delete rules, password,
language and an automatic closing date.

- **Link names** are chosen by the organiser (`spring-fair-2027` is fine) and are unique across
  the instance. Taking a name that exists returns 409 with free alternatives
  (`spring-fair-2027-2`...). A name cannot change after creation, because the link people hold
  would break. The link is the only protection: add a word nobody would guess, or set a
  password, for an album that should stay private.
- **States** are enforced on the server for every visitor request, not just hidden in the
  page: a closed event refuses uploads and deletes; an archived event is a 404.
- **Owners:** each event records who created it (`owner`). Today every admin manages every
  event; `canManage` in `events_admin.go` is the one place to narrow that to owners when
  several organisations share an instance.
- The API behind it (`/api/events`) needs a signed-in admin, JSON bodies and a same-origin
  request, since it uses the session cookie.
