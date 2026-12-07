// Login.jsx - the sign-in card.

function Login({ onSignedIn }) {
  const [email, setEmail] = React.useState('');
  const [password, setPassword] = React.useState('');
  const [busy, setBusy] = React.useState(false);
  const [error, setError] = React.useState('');
  // Default on: this drive is used from a small number of known machines, and
  // retyping a 28-character generated password every day is how passwords end
  // up on sticky notes.
  const [remember, setRemember] = React.useState(true);
  const [info, setInfo] = React.useState('');

  async function submit(e) {
    e.preventDefault();
    setError('');
    setBusy(true);
    try {
      const res = await api.login(email.trim(), password, remember);
      onSignedIn(res.email);
    } catch (err) {
      setError(err.message);
      setBusy(false);
    }
  }

  // The answer never says whether the address has an account.
  async function forgot() {
    setError(''); setInfo('');
    if (!email.trim()) { setError('Type your email address first.'); return; }
    try {
      await api.forgot(email.trim());
      setInfo('If that address has an account, a link to choose a new password is on its way.');
    } catch (err) {
      setError(err.message);
    }
  }

  return (
    <div className="min-h-screen flex items-center justify-center px-4">
      <div className="w-full max-w-sm">
        <div className="flex items-center gap-2.5 justify-center mb-6">
          <span className="w-9 h-9 rounded-xl bg-[var(--accent)] text-white flex items-center justify-center">
            <Icon name="drive" className="w-5 h-5" />
          </span>
          <span className="text-lg font-semibold tracking-tight">Drive</span>
        </div>

        <form onSubmit={submit} className="card shadow-soft p-6">
          <h1 className="text-base font-semibold">Sign in</h1>
          <p className="text-sm text-gray-500 mt-1">Your files, wherever you are.</p>

          <label className="block mt-5 text-sm font-medium">Email</label>
          <input type="email" required autoFocus value={email} autoComplete="username"
                 onChange={e => setEmail(e.target.value)}
                 className="mt-1.5 w-full rounded-lg border border-[var(--line)] px-3 py-2 text-sm outline-none focus:border-[var(--accent)]"
                 placeholder="you@example.org" />

          <label className="block mt-4 text-sm font-medium">Password</label>
          <input type="password" required value={password} autoComplete="current-password"
                 onChange={e => setPassword(e.target.value)}
                 className="mt-1.5 w-full rounded-lg border border-[var(--line)] px-3 py-2 text-sm outline-none focus:border-[var(--accent)]"
                 placeholder="••••••••••" />

          <label className="flex items-center gap-2 mt-4 text-sm text-gray-600 select-none cursor-pointer">
            <input type="checkbox" checked={remember} onChange={e => setRemember(e.target.checked)}
                   className="rounded border-[var(--line)] accent-[var(--accent)]" />
            Stay signed in on this device for 30 days
          </label>

          {info && <div className="mt-4 text-sm text-gray-600">{info}</div>}
          {error && (
            <div className="mt-4 flex items-start gap-2 text-sm text-red-600">
              <Icon name="alert" className="w-4 h-4 mt-0.5 shrink-0" />
              <span>{error}</span>
            </div>
          )}

          <button type="submit" disabled={busy} className="btn btn-primary w-full justify-center mt-5">
            {busy ? <><Spinner /> Signing in…</> : 'Sign in'}
          </button>
          <button type="button" onClick={forgot} className="mt-4 text-sm text-gray-500 underline w-full text-center">
            Forgot your password?
          </button>
        </form>
      </div>
    </div>
  );
}
