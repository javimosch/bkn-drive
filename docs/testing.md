# Testing

## One command, locally and in CI

```sh
./scripts/install-hooks.sh     # once per clone: enables the git hooks below
./scripts/dev-bkn.sh           # once: builds the bkn commit the isolation tests are pinned to
./scripts/check.sh             # everything CI runs; ./scripts/check.sh --fast skips -race and the real-bkn tests
```

`check.sh` is the single source of what "passing" means: gofmt, vet, build, unit tests (with `-race`), the isolation tests when a bkn is available (and a loud notice when not), and the generic guard. It reads `go test`'s own exit code, never a piped `tail`.

Git hooks (tracked in `.githooks`, enabled by `install-hooks.sh`):

| hook | runs |
|---|---|
| `pre-commit` | `check.sh --fast --staged`: format, vet, build, unit tests, and the generic guard on **what is staged** |
| `commit-msg` | the generic guard on the message |
| `pre-push` | the full `check.sh` (race detector, isolation tests) and the guard over every commit being pushed |

Hooks are local and `--no-verify` skips them, so CI repeats the same script on every pull request as the backstop. The pinned bkn commit lives in one place, `scripts/bkn-ref`, used by `dev-bkn.sh` and CI alike.

## What runs where

| Check | How | Needs |
|---|---|---|
| format, vet, build | `gofmt -l .`, `go vet ./...`, `./build.sh` | Go |
| unit tests | `go test -race ./...` | Go |
| UI syntax check | part of `go test`: every `ui/js/**` file is parsed as JSX (`ui_syntax_test.go`), with a broken file as a negative control | Go |
| page boot smoke test | part of `go test`: the public event page's script is **run** against a stand-in browser built from the page's own markup (`event_page_boot_test.go`) | Go |
| isolation tests | against a **real bkn** (`isolation_test.go`, harness in `integration_test.go`) | a bkn binary |
| generic guard | `scripts/check-generic.sh` | `GENERIC_GUARD_TERMS` |

The UI parser (esbuild) and the script engine (goja) are **test-only** dependencies: they are not linked into the shipped binary, which still has no dependencies.

## Running the isolation tests

They start a throwaway bkn, create two tenants (an org, a group drive, an admin, a member and a reader each), and assert what must never cross between them. They skip unless both variables are set:

```sh
BKN_BIN=/path/to/bkn \
BKN_EXAMPLES=/path/to/bkn/examples/drive \
go test -run 'Isolation|Roles|Personal|SignInGuards|EventsAdminAPI|Password|OtherSessions|Invite|Reset|Mail|Forgot|GroupOwner|Unreachable|Tenant|Members|LastOwner|OperatorManages' -v ./...
```

CI builds bkn from the commit pinned in `.github/workflows/ci.yml` (`BKN_REF`) and runs exactly this. Bump the pin deliberately, after running the suite against the new commit.

What the matrix asserts:

- a member of tenant A cannot read, list, download, preview, upload to, change, share, link or empty the bin of tenant B's drive, cannot list B's groups, and the refusals do not leak B's file names; B's drive is unchanged afterwards;
- inside a tenant a `reader` can read but not write, and a `member` can do both;
- personal drives are private to their owner;
- unauthenticated calls are refused; the events service account cannot sign in with a password; sign-in by link is off unless enabled (and works when enabled, as a positive control);
- the events admin API is limited to the superadmin.

## Checking that the tests can fail

A guard that no test notices is not tested. When you add or change a guard, break it on purpose and confirm the matching test fails, then restore it. The guards covered so far, each verified this way:

| Broken on purpose | Failing test |
|---|---|
| the service account may sign in with a password (`api.go`) | `TestSignInGuards` |
| anyone signed in may manage events (`events_admin.go`) | `TestEventsAdminAPIIsSuperadminOnly` |
| sign-in by link enabled although not configured (`urllogin.go`) | `TestSignInGuards` |
| a group drive open to everybody (bkn `drive.js`, `access()`) | `TestIsolationBetweenTenants`, `TestRolesInsideATenant` |
| readers can write (bkn `drive.js`) | `TestRolesInsideATenant` |
| personal drives open to everybody (bkn `drive.js`) | `TestPersonalDrivesArePrivate` |
| a wrong current password treated like an expired session (`password.go`) | `TestPasswordChangeEndToEnd` |
| the session is not re-established after a password change | `TestPasswordChangeEndToEnd` |
| minimum password length not enforced | `TestPasswordEndpointRefusals`, `TestPasswordMinimumFollowsTheInstanceConfig` |
| the service account may change its password | `TestPasswordEndpointRefusals` |
| other sessions never dropped when the policy says so | `TestOtherSessionsFollowThePolicy` |
| cross-site request guard removed | `TestPasswordEndpointRefusals` |
| no limit on password guesses | `TestPasswordGuessingIsLimited` |
| the instance minimum may go below bkn's floor | `TestConfigFloorAndDefaults` |
| the minimum shown to the UI differs from the one enforced | `TestPasswordMinimumFollowsTheInstanceConfig` |
| invitation hook: expiry not checked | `TestInviteExpiryRevocationAndReissue` |
| invitation hook: revoked invitations still work | `TestInviteExpiryRevocationAndReissue`, `TestRevokingAResetNeverDeletesTheAccount` |
| invitation hook: no atomic claim, so two simultaneous uses both win | `TestInviteTokenIsSingleUseUnderRace` |
| invitation hook: password policy not enforced | `TestInviteLifecycle` |
| invitation hook: the service account can get a password | `TestInviteHookRefusesTheServiceAccountToo` |
| anyone may invite into any group | `TestTenantAdminInvites` |
| a group owner may issue a password reset (account takeover) | `TestTenantAdminInvites` |
| the service account may be invited | `TestTenantAdminInvites`, `TestPasswordResetInvites` |
| another tenant's pending invitation can be taken over | `TestTenantAdminInvites` |
| invitation lists are not scoped to your groups | `TestTenantAdminInvites` |
| anyone may revoke any invitation | `TestTenantAdminInvites` |
| revoking a reset deletes the real account | `TestRevokingAResetNeverDeletesTheAccount` |
| the invitation page may be cached or leak a referrer | `TestInvitePageLeaksNothing` |
| accepting an invitation does not sign the person in | `TestInviteLifecycle` |
| forgot password: no per-address cooldown | `TestInviteEmailAndForgotPassword` |
| forgot password: unknown address does no comparable work | `TestInviteEmailAndForgotPassword` |
| forgot password: the service account is mailed | `TestInviteEmailAndForgotPassword` |
| forgot password: the link lasts longer than an hour | `TestForgotLinkLastsAboutAnHour` |
| a group owner can send unlimited invitation emails | `TestGroupOwnerInviteMailIsCapped` |
| an unreachable mail provider loses the invitation | `TestUnreachableMailProviderKeepsTheInvitation` |
| anyone may run the tenant script (not only the operator) | `TestTenantRefusals` |
| an existing organisation that is not a tenant is adopted | `TestTenantRefusals` |
| a tenant dry run writes | `TestTenantCreateIsIdempotentAndComplete`, `TestTenantRefusals` |
| running tenant create twice is not idempotent | `TestTenantCreateIsIdempotentAndComplete` |
| a group owner can make an invitee an organisation admin | `TestTenantRefusals` |
| any member may manage a group's people | `TestMembersVisibilityAndPermissions` |
| the events service account is listed or can be changed | `TestMembersVisibilityAndPermissions` |
| the last owner can be demoted | `TestLastOwnerCannotBeRemovedOrDemoted` |
| the last owner can be removed (also by the operator) | `TestLastOwnerCannotBeRemovedOrDemoted`, `TestOperatorManagesAnyGroupWithTheSameGuards` |
| a person who is not in the group can be targeted | `TestMembersVisibilityAndPermissions` |
| roles are not validated | `TestMembersVisibilityAndPermissions` |
| the member list is not scoped to the groups you own | `TestMembersVisibilityAndPermissions` |
| a UI view's script is missing from the page | `TestEveryUIComponentIsLoadedByThePage` |

The last three are in bkn's drive script, which is where tenant isolation is actually enforced: bkn-drive's tests exist so that a change in that script (or a bkn upgrade) cannot silently weaken it.

## The generic guard

This repository must not name any organisation, domain, host or real event link. `scripts/check-generic.sh` fails when a configured regular expression matches the tracked files (and, with `--range`, the commit messages in a range). It prints `FILE:LINE` only, never the matching text, because CI logs are public and the match is exactly what is being kept out.

The expression is kept **outside the repository**, so the list itself is not published: for a developer, one line in `~/.config/bkn-drive/generic-guard-terms` (comments allowed; or `GENERIC_GUARD_TERMS` in the environment), which the hooks read; for CI, a repository secret:

```sh
gh secret set GENERIC_GUARD_TERMS --repo <owner>/<repo>     # paste the regex, e.g. name1|name2|host\.example
```

Secrets are not available to pull requests from forks, and the check then reports that it was skipped. It has four modes: the tracked tree (default), `--staged` (what is about to be committed), `--message FILE` (a commit message) and `--range A..B` (the messages of a range). A term in a file that is not yet tracked is invisible to `git grep`, so the tree check only sees it once the file is staged: the pre-commit hook scans the staged content for exactly that reason.

```sh
./scripts/check-generic.sh --range origin/master..HEAD
```
