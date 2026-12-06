// Members.jsx - the people in the groups you own: invite, change roles, remove.
//
// Everything is decided by bkn (the scripts check you own the group, protect the last
// owner, hide the service account); this view only shows what it is told and reports
// what is refused.

const ROLE_LABEL = { owner: 'Owner', member: 'Member', reader: 'Reader' };
const ROLE_HELP = { owner: 'manages people', member: 'reads and writes files', reader: 'reads only' };

function Members({ toast, onLoaded }) {
  const [groups, setGroups] = React.useState(null);
  const [invites, setInvites] = React.useState([]);
  const [email, setEmail] = React.useState('');
  const [role, setRole] = React.useState('member');
  const [busy, setBusy] = React.useState(false);
  const [fresh, setFresh] = React.useState(null); // a link just created, shown once

  const load = React.useCallback(async () => {
    try {
      const [m, i] = await Promise.all([api.members(), api.invites()]);
      setGroups(m.groups || []);
      setInvites((i.invites || []).filter(x => x.status === 'pending'));
      if (onLoaded) onLoaded(m.groups || []);
    } catch (err) {
      toast('error', err.message);
      setGroups([]);
    }
  }, []);
  React.useEffect(() => { load(); }, [load]);

  async function act(fn, okMessage) {
    try { await fn(); if (okMessage) toast('ok', okMessage); await load(); }
    catch (err) { toast('error', err.message); }
  }

  async function invite(e, group) {
    e.preventDefault();
    setBusy(true);
    try {
      const r = await api.invite(group.id, email.trim(), role);
      setEmail('');
      setFresh({ email: r.email, link: r.link, emailed: r.emailed });
      toast('ok', r.emailed ? `Invitation sent to ${r.email}` : 'Invitation created');
      await load();
    } catch (err) {
      toast('error', err.message);
    } finally {
      setBusy(false);
    }
  }

  async function copy(text) {
    try { await navigator.clipboard.writeText(text); toast('ok', 'Link copied'); }
    catch (e) { toast('error', 'Could not copy; select the link and copy it by hand'); }
  }

  if (groups === null) return <p className="text-sm text-gray-500">Loading…</p>;
  if (groups.length === 0) return <p className="text-sm text-gray-500">You do not manage any shared drive.</p>;

  return (
    <div className="space-y-6">
      {groups.map(g => (
        <section key={g.id} className="card shadow-soft p-4">
          <h3 className="font-semibold">{g.name}</h3>
          <ul className="mt-3 divide-y divide-[var(--line)]">
            {g.members.map(m => (
              <li key={m.email} className="py-2 flex items-center justify-between gap-3">
                <span className="min-w-0 truncate text-sm">
                  {m.name && m.name !== m.email ? `${m.name} · ` : ''}{m.email}{m.you ? ' (you)' : ''}
                </span>
                <span className="flex items-center gap-2 shrink-0">
                  <select value={m.role} title={ROLE_HELP[m.role]}
                          onChange={e => act(() => api.memberRole(g.id, m.email, e.target.value), 'Role updated')}
                          className="rounded-lg border border-[var(--line)] px-2 py-1 text-sm">
                    {Object.keys(ROLE_LABEL).map(r => <option key={r} value={r}>{ROLE_LABEL[r]}</option>)}
                  </select>
                  <button className="btn !px-2.5" title="Remove from this drive"
                          onClick={() => { if (window.confirm(`Remove ${m.email} from ${g.name}?`)) act(() => api.memberRemove(g.id, m.email), 'Removed'); }}>
                    <Icon name="trash" />
                  </button>
                </span>
              </li>
            ))}
          </ul>

          <form onSubmit={e => invite(e, g)} className="mt-4 flex flex-wrap items-end gap-2">
            <div className="flex-1 min-w-[12rem]">
              <label className="block text-xs font-medium text-gray-600">Invite by email</label>
              <input type="email" required value={email} onChange={e => setEmail(e.target.value)}
                     placeholder="name@example.org"
                     className="mt-1 w-full rounded-lg border border-[var(--line)] px-3 py-2 text-sm outline-none focus:border-[var(--accent)]" />
            </div>
            <select value={role} onChange={e => setRole(e.target.value)}
                    className="rounded-lg border border-[var(--line)] px-2 py-2 text-sm">
              {Object.keys(ROLE_LABEL).map(r => <option key={r} value={r}>{ROLE_LABEL[r]} — {ROLE_HELP[r]}</option>)}
            </select>
            <button type="submit" disabled={busy} className="btn btn-primary">{busy ? 'Sending…' : 'Invite'}</button>
          </form>
        </section>
      ))}

      {fresh && (
        <div className="card shadow-soft p-4 text-sm">
          <p>
            {fresh.emailed ? <>An email with the link was sent to <b>{fresh.email}</b>. </> : <>Email is not set up here, or it failed: give <b>{fresh.email}</b> this link yourself. </>}
            It works once and is shown only now.
          </p>
          <p className="mt-2 flex items-center gap-2">
            <input readOnly value={fresh.link} onFocus={e => e.target.select()}
                   className="flex-1 min-w-0 rounded-lg border border-[var(--line)] px-3 py-1.5 font-mono text-xs" />
            <button className="btn !px-2.5" onClick={() => copy(fresh.link)}><Icon name="copy" /></button>
            <button className="btn" onClick={() => setFresh(null)}>Done</button>
          </p>
        </div>
      )}

      {invites.length > 0 && (
        <section className="card shadow-soft p-4">
          <h3 className="font-semibold">Waiting to accept</h3>
          <ul className="mt-3 divide-y divide-[var(--line)]">
            {invites.map(i => (
              <li key={i.id} className="py-2 flex items-center justify-between gap-3 text-sm">
                <span className="truncate">{i.email} <span className="text-gray-400">· {ROLE_LABEL[i.role] || i.role} · until {String(i.expires_at).slice(0, 10)}</span></span>
                <button className="btn" onClick={() => act(() => api.inviteRevoke(i.id), 'Invitation cancelled')}>Cancel</button>
              </li>
            ))}
          </ul>
        </section>
      )}
    </div>
  );
}
