// Events.jsx - the public photo albums: their links, state and settings.
//
// An event is a folder with a public face: a link anybody holding it can open to
// see and add photos, with rules (who may delete, a password) and a life
// (open -> view only -> archived). The photos themselves live in the drive.

const STATE_STYLE = {
  open:     'bg-green-50 text-green-700',
  closed:   'bg-amber-50 text-amber-700',
  archived: 'bg-gray-100 text-gray-600',
};
const STATE_LABEL = { open: 'Open', closed: 'View only', archived: 'Archived' };
const DELETE_LABEL = { none: 'no deleting', own: 'uploader can delete', any: 'anyone can delete' };

function eventURL(ev) { return `${window.location.origin}${ev.path}`; }

function Chip({ children, icon }) {
  return (
    <span className="inline-flex items-center gap-1 rounded-full border border-[var(--line)] px-2 py-0.5 text-xs text-gray-600">
      {icon && <Icon name={icon} className="w-3 h-3" />}{children}
    </span>
  );
}

function EventCard({ ev, onEdit, onDelete, onState, onCopy }) {
  return (
    <div className="card shadow-soft p-4">
      <div className="flex items-start justify-between gap-3">
        <div className="min-w-0">
          <div className="flex items-center gap-2 flex-wrap">
            <h3 className="font-semibold truncate">{ev.title}</h3>
            <span className={`rounded-full px-2 py-0.5 text-xs font-medium ${STATE_STYLE[ev.state]}`}>{STATE_LABEL[ev.state]}</span>
          </div>
          {ev.state === 'archived'
            ? <p className="mt-1 text-sm text-gray-400 font-mono truncate">/e/{ev.slug} <span className="font-sans">(link is off)</span></p>
            : (
              <p className="mt-1 text-sm font-mono truncate">
                <a className="text-[var(--accent)] hover:underline" href={ev.path} target="_blank" rel="noopener">{eventURL(ev).replace(/^https?:\/\//, '')}</a>
              </p>
            )}
        </div>
        <div className="flex gap-1.5 shrink-0">
          {ev.state !== 'archived' && (
            <>
              <button className="btn !px-2.5" title="Copy the link" onClick={() => onCopy(ev)}><Icon name="copy" /></button>
              <a className="btn !px-2.5" title="Open the page" href={ev.path} target="_blank" rel="noopener"><Icon name="external" /></a>
            </>
          )}
          <button className="btn" onClick={() => onEdit(ev)}><Icon name="pencil" /> Edit</button>
        </div>
      </div>

      <div className="mt-3 flex flex-wrap gap-1.5">
        <Chip>{ev.files} file{ev.files === 1 ? '' : 's'} · {humanBytes(ev.bytes)}</Chip>
        <Chip>{ev.view ? 'visitors see photos' : 'upload only'}</Chip>
        <Chip>{ev.upload ? 'uploads on' : 'uploads off'}</Chip>
        <Chip>{DELETE_LABEL[ev.delete]}{ev.delete !== 'none' ? ` (${ev.delete_confirm}× confirm)` : ''}</Chip>
        {ev.has_password && <Chip icon="lock">password</Chip>}
        <Chip>{(ev.lang || ev.lang_effective).toUpperCase()}</Chip>
        {ev.closes_at && ev.state === 'open' && <Chip icon="calendar">closes {ev.closes_at}</Chip>}
        {ev.closes_at && ev.state === 'closed' && <Chip icon="calendar">closed {ev.closes_at}</Chip>}
      </div>

      <div className="mt-3 pt-3 border-t border-[var(--line)] flex items-center justify-between gap-2 text-sm">
        <div className="flex gap-2 flex-wrap">
          {ev.state === 'open' && <button className="btn" title="Nobody can add or delete any more; people can still look" onClick={() => onState(ev, 'closed', 'Event closed: view only')}>Close</button>}
          {ev.state === 'closed' && <button className="btn" onClick={() => onState(ev, 'open', 'Event reopened')}>Reopen</button>}
          {ev.state !== 'archived' && <button className="btn" title="Switch the link off and keep the files" onClick={() => onState(ev, 'archived', 'Event archived: the link is off')}>Archive</button>}
          {ev.state === 'archived' && <button className="btn" onClick={() => onState(ev, 'open', 'Event restored')}>Restore</button>}
        </div>
        <button className="text-gray-400 hover:text-red-600 flex items-center gap-1" onClick={() => onDelete(ev)}>
          <Icon name="trash" /> Delete
        </button>
      </div>
    </div>
  );
}

function Events({ toast }) {
  const [events, setEvents] = React.useState(null);
  const [editing, setEditing] = React.useState(undefined);   // undefined = closed, null = new, object = edit
  const [deleting, setDeleting] = React.useState(null);

  const load = React.useCallback(async () => {
    try { setEvents((await api.events()).events); }
    catch (err) { toast('error', err.message); setEvents([]); }
  }, [toast]);
  React.useEffect(() => { load(); }, [load]);

  async function copy(ev) {
    try { await navigator.clipboard.writeText(eventURL(ev)); toast('ok', 'Link copied'); }
    catch (e) { window.prompt('Copy this link', eventURL(ev)); }
  }
  async function setState(ev, status, message) {
    try { await api.eventUpdate(ev.slug, { status }); toast('ok', message); load(); }
    catch (err) { toast('error', err.message); }
  }

  return (
    <div className="max-w-3xl">
      <div className="flex items-start justify-between gap-4 mb-4">
        <p className="text-sm text-gray-500">
          Public albums: anyone with the link can see and add photos, without an account.
          Close an album when the event is over, archive it to switch the link off.
        </p>
        <button className="btn btn-primary shrink-0" onClick={() => setEditing(null)}><Icon name="plus" /> New event</button>
      </div>

      {events === null && <div className="py-10 flex justify-center text-gray-400"><Spinner className="w-5 h-5" /></div>}
      {events && events.length === 0 && (
        <div className="card shadow-soft p-8 text-center text-sm text-gray-500">
          No events yet. Create one to get a link people can use to share photos.
        </div>
      )}
      <div className="space-y-3">
        {(events || []).map(ev => (
          <EventCard key={ev.slug} ev={ev} onCopy={copy} onEdit={e => setEditing(e)} onDelete={e => setDeleting(e)} onState={setState} />
        ))}
      </div>

      {editing !== undefined && (
        <EventForm event={editing} toast={toast} onClose={() => setEditing(undefined)}
                   onSaved={() => { setEditing(undefined); load(); }} />
      )}
      {deleting && (
        <EventDelete event={deleting} toast={toast} onClose={() => setDeleting(null)}
                     onDeleted={() => { setDeleting(null); load(); }} />
      )}
    </div>
  );
}
