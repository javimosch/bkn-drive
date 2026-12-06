// Password.jsx - change your own password.

function PasswordForm({ onClose, onSignedOut, toast }) {
  const [current, setCurrent] = React.useState('');
  const [next, setNext] = React.useState('');
  const [again, setAgain] = React.useState('');
  const [min, setMin] = React.useState(8);
  const [busy, setBusy] = React.useState(false);
  const [error, setError] = React.useState('');

  // the minimum is the instance's policy, so ask the server rather than assume
  React.useEffect(() => {
    api.me().then(m => { if (m.password_min) setMin(m.password_min); }).catch(() => {});
  }, []);

  const tooShort = next.length > 0 && next.length < min;
  const mismatch = again.length > 0 && again !== next;
  const ready = current && next.length >= min && again === next && next !== current;

  async function submit(e) {
    e.preventDefault();
    setError(''); setBusy(true);
    try {
      const r = await api.changePassword(current, next);
      if (r.signed_out) {
        toast('ok', r.message || 'Password changed; please sign in again');
        onSignedOut();
        return;
      }
      const n = r.other_sessions_dropped_now || 0;
      toast('ok', n > 0 ? `Password changed; ${n} other session${n === 1 ? '' : 's'} signed out` : 'Password changed');
      onClose();
    } catch (err) {
      setError(err.message);
      setBusy(false);
    }
  }

  return (
    <Modal title="Change password" onClose={onClose}>
      <form onSubmit={submit}>
        <Field label="Current password">
          <input className={inputCls} type="password" autoFocus autoComplete="current-password"
                 value={current} onChange={e => setCurrent(e.target.value)} />
        </Field>
        <Field label="New password" hint={`At least ${min} characters.`}>
          <input className={inputCls} type="password" autoComplete="new-password"
                 value={next} onChange={e => setNext(e.target.value)} />
        </Field>
        {tooShort && <p className="mt-1 text-xs text-red-600">That is {next.length}; the minimum is {min}.</p>}
        <Field label="New password, again">
          <input className={inputCls} type="password" autoComplete="new-password"
                 value={again} onChange={e => setAgain(e.target.value)} />
        </Field>
        {mismatch && <p className="mt-1 text-xs text-red-600">The two do not match.</p>}

        {error && (
          <div className="mt-4 flex items-start gap-2 text-sm text-red-600">
            <Icon name="alert" className="w-4 h-4 mt-0.5 shrink-0" /><span>{error}</span>
          </div>
        )}
        <div className="mt-6 flex justify-end gap-2">
          <button type="button" className="btn" onClick={onClose}>Cancel</button>
          <button type="submit" className="btn btn-primary" disabled={busy || !ready}>
            {busy ? <><Spinner /> Saving…</> : 'Change password'}
          </button>
        </div>
      </form>
    </Modal>
  );
}
