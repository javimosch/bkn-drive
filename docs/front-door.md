# The front door: landing page, sign-in, and the events account

## Routes

| URL | signed out | signed in |
|---|---|---|
| `/` | the landing page | the drive |
| `/login` | the sign-in form | the drive |
| `/#/login` | redirects to `/login` | |
| `/e/<slug>` | event gallery (public, no account) | same |

The landing page is `BKN_DRIVE_LANDING_FILE` (any self-contained HTML, read on
every request so edits show immediately) or a built-in page. A good landing page
is self-contained: no web fonts and no third-party requests.
Accounts are created by an operator (`bkn auth user create`); the landing page
points people at a mailto to ask for one.

Every account gets its own drive, each with the global quota (`policy-set`), so
size that policy to the disk you actually have.

## Why the events account cannot sign in with a password

Event galleries act as one service account (`BKN_DRIVE_EVENT_EMAIL`). bkn
throttles failed logins **per email**: 10 failures in a rolling 15 minutes, and
while that is active it refuses even the correct password. With a public sign-in
form, anyone sending wrong passwords for that address could keep every gallery
down. So `/api/login` answers "wrong email or password" for that account without
asking bkn, and the failure counter can never be filled from the internet.

The owner reaches that drive with the auto-login key link
(`BKN_DRIVE_AUTOLOGIN_*`): `https://host/?k=<key>` signs in as the account,
drops the key from the address bar, and lasts 30 days. Keep the link secret, and
rotate it by changing the key and restarting.

## Footer credit

`BKN_DRIVE_CREDIT_FILE` is an optional HTML fragment (your organisation, a note,
an icon) dropped into the footer of the app and of event pages, next to the link
to this project. It is your own file, read per request, and is not escaped, so
only point it at content you trust.

## Sign-in by link (opt-in, weaker)

`BKN_DRIVE_URL_LOGIN=1` accepts `https://host/?c=<base64 of "email:password">` (also on
`/login`). The server signs the person in and redirects to `/`, so the credentials
leave the address bar; a bad link just lands on the sign-in form. The events account
is refused here too.

It is convenient for a private bookmark page and the weakest option in this project:
the link carries a reusable password, base64 is not protection, and a URL can end up
in browser history, a screenshot or a log. Leave it off unless you accept that, and
use an account that holds nothing precious. The auto-login key link is the same idea
with a revocable key instead of the account's password.
