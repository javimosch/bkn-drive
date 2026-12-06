# Invitations and password resets

People are invited with a **link**. Nobody is ever sent a password, and no password is stored: the account is created with a random one that nobody sees, and the invited person chooses their own when they open the link.

## How it works

The logic runs **inside bkn** (two scripts and one public hook in `bkn-scripts/`); the web server only carries requests to it and signs the person in afterwards. The web server never holds bkn's admin token, and it never stores a token or a password.

1. Someone with the right to invite creates an invitation. bkn creates the account, adds it to the group, and returns a random 192-bit **token** exactly once. Only the **hash** of the token is stored (as the record's id), so it cannot be recovered or read back from the database.
2. The link is `https://<your drive>/invite/<token>`. The page greets only the holder of the link, asks for a password (twice), and sends it to the hook.
3. The hook checks the token (exists, not expired, not used, not revoked), checks the password against the instance policy, claims the invitation atomically (so two simultaneous uses cannot both win), sets the password, and answers. The server then signs the person in.

Every failure looks identical (`this link is not valid`), so a wrong, expired, used or revoked link cannot be told apart from one that never existed. The hook is public, so its **rate limit** matters; the web server also applies the sign-in limit per address.

## Who may invite

| who | may | notes |
|---|---|---|
| the operator (bkn's admin token, via the CLI) | invite anyone anywhere; issue **password resets** | |
| an **owner of a group** | invite new people into that group (`owner`, `member` or `reader`); list and revoke those invitations | through the app's API; one tenant can never see, replace or revoke another's |
| anyone else | nothing | |

Rules that hold for everyone:

- an address that already has an account cannot be "invited": add the existing person to the group from the members list instead;
- a pending invitation made by someone else cannot be replaced or revoked (otherwise one tenant could take over another's invitation); the person who made it can re-issue it, and only the newest link works;
- the events **service account** can never be invited, reset, or given a password;
- a **password reset** (an invitation for an account that exists) is operator-only: if a group owner could reset a member's password, they could sign in as that member.

Revoking an invitation that created an account nobody has signed into removes that account with it. Revoking a reset never touches the real account.

## Operator commands

Need bkn's admin token in a mode-600 file (`BKN_DRIVE_ADMIN_TOKEN_FILE`) and `BKN_URL`. Set `BKN_DRIVE_PUBLIC_URL` (or pass `--url`) to print a full link.

```sh
bkn-drive invite create --email a@example.org --group <group id> [--role member] [--days 7] [--name "A. Person"]
bkn-drive invite create --email a@example.org --reset         # a password reset for an existing account
bkn-drive invite list [--status pending]
bkn-drive invite revoke <id>                                  # an id (or a prefix of at least 8 characters) from `list`
```

The link is shown **once**. Default lifetime 7 days, at most 30.

## For people who own a group (the app's API)

`POST /api/invites` `{email, group, role, days}` returns the link; `GET /api/invites` lists the invitations for your groups; `POST /api/invites/revoke` `{id}`. They use your session, require JSON from the app's own origin, and every rule above is enforced by bkn, not by the web server.

## Installing it

The scripts live inside bkn, so installing them is done where the `bkn` command line reaches bkn's database:

```sh
BKN_DRIVE_EVENT_EMAIL=events@example.org ./deploy/install-scripts.sh
```

It is idempotent: it creates what is missing and updates what exists, so running it again after an upgrade is the upgrade. `BKN_DRIVE_EVENT_EMAIL` is stored privately in bkn so the scripts can refuse the service account.

## Settings

`password_min` (see [accounts](accounts.md)) is read by the hook from the same bkn entry the web server uses, so the page and the hook cannot disagree. `BKN_DRIVE_DEFAULT_LANG` (`fr` or `en`) chooses the language of the invitation page.

## Email delivery and "forgot password"

Optional. Without it, invitations still work: the operator or group owner gets the link and passes it on.

With it, the scripts inside bkn send the link by email through [Resend](https://resend.com), and the sign-in page gets a **Forgot your password?** link.

Configure one **encrypted** entry in bkn (never in a file in this repo, never in the web server's environment):

```sh
echo '{"key":"re_...","from":"no-reply@example.org","link_base":"https://drive.example.org","lang":"fr"}' \
  | bkn kv set drive.mail --type encrypted --stdin
```

- `key`, `from`, `link_base` are required; `lang` is `fr` or `en` (default `en`); `api` overrides the provider URL (used by the tests).
- The scripts may reach only the mail host (`api.resend.com` by default; `BKN_DRIVE_MAIL_HOST` at install time). bkn refuses private addresses unless its operator allows them.
- Send with `bkn-drive invite create ... --send`, or `"send": true` from the app's API. If the provider is down or refuses, `emailed` is `false` and the invitation still exists: the link is returned as usual.
- A group owner can have at most 20 invitation emails sent per hour.

**Forgot password**: `POST /api/forgot {email}`. The reply is identical whether or not the address has an account, an unknown address does comparable outbound work so timing does not tell either, and the reset token goes only to the mailbox (it never passes through the web server). One request per address per 10 minutes; the link works once and lasts one hour; the events service account is never mailed. Using the link ends every session of the account.
