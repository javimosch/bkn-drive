# Accounts

## Changing your password

Every signed-in person has a key icon in the sidebar footer: current password, new password, confirmation. It calls bkn's own change-password with the person's own session, so no admin token is involved, and it is rate-limited (5 attempts per 15 minutes per account, deliberately below bkn's own limit of 10, so guessing through this form cannot lock the real owner out of signing in).

The events service account has no password screen: its password lives in a file the galleries read, so changing it here would break every gallery. The endpoint refuses it.

### What bkn does to sessions (and what that means for the setting)

bkn ends **every** session of an account when its password changes, including the one making the change. Two consequences, both handled:

- the session that changed the password is signed in again with the new password straight away, so the person is not signed out when the 15-minute access token ends;
- other browsers stop working within that same 15 minutes whatever you configure. `revoke_other_sessions` only decides whether they are also signed out **immediately** (this server drops its copy of those sessions at once) or when their next refresh fails.

## Instance policy

Two settings, stored in **one public entry in bkn's key-value store** (`drive.config`), so the web server and bkn's own scripts read the same numbers and cannot disagree:

| setting | default | meaning |
|---|---|---|
| `password_min` | `8` | minimum length of a new password |
| `revoke_other_sessions` | `false` | sign the person's other browsers out immediately on a password change |

```sh
export BKN_URL=http://127.0.0.1:8804
export BKN_DRIVE_ADMIN_TOKEN_FILE=/etc/bkn-drive/bkn-admin.token     # bkn's admin token, mode 600
bkn-drive config get
bkn-drive config set password_min=12 revoke_other_sessions=true
```

The web server picks a change up within 30 seconds. `config set` needs bkn's admin token, read from a file (never from an argument), and the web server does not use it for this.

**`password_min` cannot go below 8.** bkn itself rejects any password shorter than 8 characters on every create and update (`MinPasswordLen` in bkn's auth), so a lower setting could never be honoured; `config set password_min=4` is refused with that explanation. Lowering the floor would be a change in bkn.

## Who is an administrator

- **`BKN_DRIVE_SUPERADMIN`** is one address: the operator of the instance. It is configuration, so nothing a tenant can do grants it.
- Administrators of an organisation are **data**: bkn organisation admins and group owners. They are never listed in an environment variable.
