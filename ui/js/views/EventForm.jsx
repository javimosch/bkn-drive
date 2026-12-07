// EventForm.jsx - create or edit an event, and the confirmation for deleting one.

function slugify(text) {
  return String(text || '')
    .normalize('NFD').replace(/[̀-ͯ]/g, '')   // é -> e
    .toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-+|-+$/g, '').slice(0, 60);
}

function Modal({ title, onClose, children, wide }) {
  React.useEffect(() => {
    const onKey = e => { if (e.key === 'Escape') onClose(); };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [onClose]);
  return (
    <div className="fixed inset-0 z-40 bg-black/40 flex items-start justify-center overflow-y-auto p-4"
         onMouseDown={e => { if (e.target === e.currentTarget) onClose(); }}>
      <div className={`card shadow-soft w-full ${wide ? 'max-w-lg' : 'max-w-md'} my-8 p-5`}>
        <h3 className="text-base font-semibold mb-4">{title}</h3>
        {children}
      </div>
    </div>
  );
}

function Field({ label, hint, children }) {
  return (
    <label className="block mt-4">
      <span className="block text-sm font-medium">{label}</span>
      {children}
      {hint && <span className="block mt-1 text-xs text-gray-500">{hint}</span>}
    </label>
  );
}

const inputCls = 'mt-1.5 w-full rounded-lg border border-[var(--line)] px-3 py-2 text-sm outline-none focus:border-[var(--accent)] bg-white';

function Check({ checked, onChange, children }) {
  return (
    <label className="flex items-center gap-2 mt-2 text-sm cursor-pointer select-none">
      <input type="checkbox" checked={checked} onChange={e => onChange(e.target.checked)}
             className="rounded border-[var(--line)] accent-[var(--accent)]" />
      {children}
    </label>
  );
}

function EventForm({ event, onClose, onSaved, toast }) {
  const isNew = !event;
  const [f, setF] = React.useState(() => ({
    title: event ? event.title : '',
    slug: event ? event.slug : '',
    view: event ? event.view : true,
    upload: event ? event.upload : true,
    del: event ? event.delete : 'own',
    confirm: event ? event.delete_confirm : 2,
    lang: event ? event.lang : '',
    closes_at: event ? event.closes_at : '',
    status: event ? event.status : 'open',
    password: '',
    clear_password: false,
  }));
  const [slugTouched, setSlugTouched] = React.useState(!isNew);
  const [busy, setBusy] = React.useState(false);
  const [error, setError] = React.useState('');
  const [suggestions, setSuggestions] = React.useState([]);
  const set = (k, v) => setF(prev => ({ ...prev, [k]: v }));

  async function submit(e) {
    e.preventDefault();
    setError(''); setSuggestions([]); setBusy(true);
    const body = {
      title: f.title, view: f.view, upload: f.upload, delete: f.del, delete_confirm: Number(f.confirm),
      lang: f.lang, closes_at: f.closes_at,
    };
    if (f.password) body.password = f.password;
    if (f.clear_password) body.clear_password = true;
    try {
      if (isNew) {
        body.slug = f.slug;
        await api.eventCreate(body);
        toast('ok', 'Event created');
      } else {
        body.status = f.status;
        await api.eventUpdate(event.slug, body);
        toast('ok', 'Saved');
      }
      onSaved();
    } catch (err) {
      setError(err.message);
      setSuggestions(err.suggestions || []);
      setBusy(false);
    }
  }

  const origin = window.location.origin;
  return (
    <Modal title={isNew ? 'New event' : `Edit “${event.title}”`} onClose={onClose} wide>
      <form onSubmit={submit}>
        <Field label="Title" hint="Shown at the top of the page.">
          <input className={inputCls} value={f.title} autoFocus placeholder="Spring fair 2027"
                 onChange={e => { set('title', e.target.value); if (!slugTouched) set('slug', slugify(e.target.value)); }} />
        </Field>

        <Field label="Link name"
               hint={isNew ? 'Easy to remember is fine (spring-fair-2027). The link is the only protection, so add a word nobody would guess, or set a password, when the album should stay private.'
                           : 'The link name cannot change: the link people already have would stop working.'}>
          <div className="mt-1.5 flex items-center rounded-lg border border-[var(--line)] bg-white overflow-hidden focus-within:border-[var(--accent)]">
            <span className="pl-3 pr-1 text-sm text-gray-400 whitespace-nowrap">{origin.replace(/^https?:\/\//, '')}/e/</span>
            <input className="flex-1 py-2 pr-3 text-sm outline-none bg-transparent" value={f.slug} disabled={!isNew}
                   placeholder="spring-fair-2027" maxLength={61}
                   onChange={e => { setSlugTouched(true); set('slug', slugify(e.target.value)); }} />
          </div>
        </Field>
        {suggestions.length > 0 && (
          <div className="mt-2 flex flex-wrap items-center gap-2 text-xs">
            <span className="text-gray-500">Try</span>
            {suggestions.map(s => (
              <button key={s} type="button" className="btn !py-1 !px-2 !text-xs"
                      onClick={() => { set('slug', s); setSuggestions([]); setError(''); }}>{s}</button>
            ))}
          </div>
        )}

        <div className="mt-4">
          <span className="block text-sm font-medium">Visitors can</span>
          <Check checked={f.view} onChange={v => set('view', v)}>see the photos and videos</Check>
          <Check checked={f.upload} onChange={v => set('upload', v)}>add photos and videos</Check>
        </div>

        <div className="mt-4 grid grid-cols-2 gap-3">
          <Field label="Deleting">
            <select className={inputCls} value={f.del} onChange={e => set('del', e.target.value)}>
              <option value="none">Nobody (attempts are reported)</option>
              <option value="own">Only who uploaded it</option>
              <option value="any">Anyone</option>
            </select>
          </Field>
          <Field label="Ask before deleting">
            <select className={inputCls} value={f.confirm} onChange={e => set('confirm', e.target.value)}>
              <option value={2}>Twice</option>
              <option value={1}>Once</option>
            </select>
          </Field>
        </div>

        <div className="mt-1 grid grid-cols-2 gap-3">
          <Field label="Language">
            <select className={inputCls} value={f.lang} onChange={e => set('lang', e.target.value)}>
              <option value="">Server default</option>
              <option value="fr">Français</option>
              <option value="en">English</option>
            </select>
          </Field>
          <Field label="Closes on" hint="View-only from that day.">
            <input type="date" className={inputCls} value={f.closes_at} onChange={e => set('closes_at', e.target.value)} />
          </Field>
        </div>

        {!isNew && (
          <Field label="State">
            <select className={inputCls} value={f.status} onChange={e => set('status', e.target.value)}>
              <option value="open">Open</option>
              <option value="closed">Closed (view only)</option>
              <option value="archived">Archived (link switched off, files kept)</option>
            </select>
          </Field>
        )}

        <Field label="Password"
               hint={event && event.has_password ? 'A password is set. Type a new one to replace it.' : 'Optional. One shared password for everybody with the link.'}>
          <input className={inputCls} type="text" autoComplete="off" value={f.password}
                 placeholder={event && event.has_password ? '(unchanged)' : 'none'}
                 onChange={e => set('password', e.target.value)} />
        </Field>
        {event && event.has_password && (
          <Check checked={f.clear_password} onChange={v => set('clear_password', v)}>Remove the password</Check>
        )}

        {error && (
          <div className="mt-4 flex items-start gap-2 text-sm text-red-600">
            <Icon name="alert" className="w-4 h-4 mt-0.5 shrink-0" /><span>{error}</span>
          </div>
        )}
        <div className="mt-6 flex justify-end gap-2">
          <button type="button" className="btn" onClick={onClose}>Cancel</button>
          <button type="submit" className="btn btn-primary" disabled={busy || (isNew && f.slug.length < 2)}>
            {busy ? <><Spinner /> Saving…</> : (isNew ? 'Create event' : 'Save')}
          </button>
        </div>
      </form>
    </Modal>
  );
}

function EventDelete({ event, onClose, onDeleted, toast }) {
  const [typed, setTyped] = React.useState('');
  const [bin, setBin] = React.useState(true);
  const [busy, setBusy] = React.useState(false);

  async function go() {
    setBusy(true);
    try {
      await api.eventDelete(event.slug, { confirm: typed, files: bin ? 'bin' : 'keep' });
      toast('ok', bin ? 'Event deleted; its files are in the bin' : 'Event deleted; its files were kept');
      onDeleted();
    } catch (err) {
      toast('error', err.message);
      setBusy(false);
    }
  }

  return (
    <Modal title={`Delete “${event.title}”?`} onClose={onClose}>
      <p className="text-sm text-gray-600">
        The link <span className="font-mono text-xs">/e/{event.slug}</span> stops working for good.
        {event.files > 0 && <> It holds {event.files} file{event.files === 1 ? '' : 's'} ({humanBytes(event.bytes)}).</>}
      </p>
      <Check checked={bin} onChange={setBin}>Also move its files to the bin (restorable for 30 days)</Check>
      <Field label={`Type ${event.slug} to confirm`}>
        <input className={inputCls} value={typed} autoFocus onChange={e => setTyped(e.target.value)} />
      </Field>
      <div className="mt-6 flex justify-end gap-2">
        <button className="btn" onClick={onClose}>Cancel</button>
        <button className="btn !bg-red-600 !border-red-600 !text-white" disabled={busy || typed !== event.slug} onClick={go}>
          {busy ? <><Spinner /> Deleting…</> : 'Delete event'}
        </button>
      </div>
    </Modal>
  );
}
