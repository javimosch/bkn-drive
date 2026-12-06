# Tenants

A **tenant** is one organisation using the drive: its own admin, its own shared drive, its own storage quota, invisible to every other tenant.

Concretely, `tenant create` sets up, inside bkn:

- an **organisation** (the tenant's slug);
- one **shared group drive**, owned by the tenant's admin;
- a **storage quota** for the whole tenant (optional; otherwise the instance policy applies);
- the events **service account** as a member of the group, when one is configured, so event galleries can store into it;
- the tenant's **admin account**, created by an invitation: they receive a link and choose their own password. They become admin of the organisation and owner of the group.

## Commands (operator)

They need bkn's admin token in a mode-600 file (`BKN_DRIVE_ADMIN_TOKEN_FILE`) and `BKN_URL`; the scripts must be installed ([invitations](invitations.md#installing-it)).

```sh
bkn-drive tenant create spring-fair-org --name "Spring Fair" --admin boss@example.org --quota-gb 20 [--send]
bkn-drive tenant create spring-fair-org --admin boss@example.org --dry-run   # what would be done
bkn-drive tenant list
bkn-drive tenant show spring-fair-org
```

- **Idempotent.** Running `create` again finds the tenant and changes nothing. Until the admin has accepted, it issues them a fresh link (the old one stops working); once they have, it says the address already has an account.
- **`--send`** also emails the link (see [email delivery](invitations.md#email-delivery-and-forgot-password)); otherwise the link is printed once.
- **Never adopts.** If an organisation with that slug exists and was not made by `tenant create`, it is refused.
- **No `tenant delete`.** Removing a tenant's files and accounts is deliberately a manual operation that someone looks at.
- A person who already has an account elsewhere cannot be made the admin of a new tenant through an invitation (one account, one tenant for now).

## Isolation

Tenants are isolated by bkn's organisations and the group drive's membership. The [isolation tests](testing.md) check, against a real bkn, that one tenant can neither see nor touch another's files, members, invitations or quota.

The `drive-tenant` script runs for the operator only. It checks that itself as well as relying on bkn's default, and a test installs it with the widest access to prove that check holds. A tenant admin can invite people into their own group, but can never make anyone an administrator of the organisation: only the operator can.

## Members (for tenant admins)

People who own a shared drive get a **Members** entry in the app (others do not see it). There they can:

- see who is in each drive they own, with roles (**Owner** manages people, **Member** reads and writes, **Reader** reads only);
- change a role or remove someone;
- **invite by email**: an email with the link is sent when delivery is set up, otherwise the link is shown once to pass on yourself; pending invitations can be cancelled.

Rules enforced inside bkn, not by the page:

- only an owner of a group can manage it, and never another tenant's;
- the **last owner** can be neither demoted nor removed (a drive nobody can manage), by anyone, operator included;
- the events **service account** is invisible and cannot be changed;
- removing someone takes away their access to that drive; their account stays (it may belong to other drives), and an operator can delete it.
