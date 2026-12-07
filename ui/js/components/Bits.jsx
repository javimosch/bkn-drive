// Bits.jsx - the small shared pieces: icons, toasts, quota, empty states.

function Icon({ name, className = 'w-4 h-4' }) {
  const paths = {
    folder:   'M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V7z',
    file:     'M7 3h7l5 5v13a1 1 0 0 1-1 1H7a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1zM14 3v5h5',
    upload:   'M12 16V4m0 0L8 8m4-4 4 4M4 17v2a1 1 0 0 0 1 1h14a1 1 0 0 0 1-1v-2',
    download: 'M12 4v12m0 0 4-4m-4 4-4-4M4 17v2a1 1 0 0 0 1 1h14a1 1 0 0 0 1-1v-2',
    trash:    'M4 7h16M9 7V5a1 1 0 0 1 1-1h4a1 1 0 0 1 1 1v2m2 0v12a1 1 0 0 1-1 1H8a1 1 0 0 1-1-1V7',
    plus:     'M12 5v14M5 12h14',
    share:    'M8 12a2 2 0 1 1-4 0 2 2 0 0 1 4 0zm12-6a2 2 0 1 1-4 0 2 2 0 0 1 4 0zm0 12a2 2 0 1 1-4 0 2 2 0 0 1 4 0zM8.7 11 16 7.3M8.7 13l7.3 3.7',
    pencil:   'M4 20h4L20 8l-4-4L4 16v4z',
    logout:   'M15 12H4m0 0 4-4m-4 4 4 4M13 4h5a1 1 0 0 1 1 1v14a1 1 0 0 1-1 1h-5',
    spinner:  'M12 3a9 9 0 1 0 9 9',
    check:    'M5 13l4 4L19 7',
    alert:    'M12 9v4m0 4h.01M10.3 4.3 2.6 18a1.5 1.5 0 0 0 1.3 2.2h16.2a1.5 1.5 0 0 0 1.3-2.2L13.7 4.3a1.5 1.5 0 0 0-2.6 0z',
    drive:    'M4 4h16v6H4zM4 14h16v6H4zM7 7h.01M7 17h.01',
    key:      'M15 7a4 4 0 1 1-3.5 5.9L4 20.4V22h2v-2h2v-2h2l2.4-2.4A4 4 0 0 1 15 7zm1.5 2h.01',
    calendar: 'M7 3v3m10-3v3M4 8h16M5 5h14a1 1 0 0 1 1 1v13a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V6a1 1 0 0 1 1-1z',
    link:     'M10 14a4 4 0 0 0 5.7 0l3-3a4 4 0 0 0-5.7-5.7l-1 1M14 10a4 4 0 0 0-5.7 0l-3 3a4 4 0 0 0 5.7 5.7l1-1',
    lock:     'M7 11V8a5 5 0 0 1 10 0v3M6 11h12a1 1 0 0 1 1 1v7a1 1 0 0 1-1 1H6a1 1 0 0 1-1-1v-7a1 1 0 0 1 1-1z',
    copy:     'M9 9h10a1 1 0 0 1 1 1v10a1 1 0 0 1-1 1H9a1 1 0 0 1-1-1V10a1 1 0 0 1 1-1zM5 15H4a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1h10a1 1 0 0 1 1 1v1',
    users:    'M16 11a3 3 0 1 0 0-6 3 3 0 0 0 0 6zM8 12a3 3 0 1 0 0-6 3 3 0 0 0 0 6zM2 20a6 6 0 0 1 12 0M14 14.5A5 5 0 0 1 22 20',
    external: 'M14 4h6v6M20 4l-9 9M18 14v5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V7a1 1 0 0 1 1-1h5',
  };
  return (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.7"
         strokeLinecap="round" strokeLinejoin="round" className={className}>
      <path d={paths[name] || paths.file} />
    </svg>
  );
}

// Toasts report what went wrong in the drive's own words. bkn's messages say
// which rule bound you and by how much, and paraphrasing them into "an error
// occurred" would throw away the only useful part.
function Toasts({ items, onDismiss }) {
  if (!items.length) return null;
  return (
    <div className="fixed bottom-5 right-5 z-50 flex flex-col gap-2 w-[22rem]">
      {items.map(t => (
        <div key={t.id}
             className={`toast card shadow-soft px-4 py-3 flex gap-3 items-start ${t.kind === 'error' ? 'border-red-200' : 'border-emerald-200'}`}>
          <div className={t.kind === 'error' ? 'text-red-600 mt-0.5' : 'text-emerald-600 mt-0.5'}>
            <Icon name={t.kind === 'error' ? 'alert' : 'check'} />
          </div>
          <div className="flex-1 text-sm leading-snug">{t.message}</div>
          <button onClick={() => onDismiss(t.id)}
                  className="text-gray-400 hover:text-gray-700 text-sm leading-none">×</button>
        </div>
      ))}
    </div>
  );
}

function Quota({ quota, onBin }) {
  if (!quota) return <div className="h-12" />;
  const used = Number(quota.usage?.used_bytes || 0);
  const max = Number(quota.limits?.max_storage_bytes || 0);
  const pct = max > 0 ? Math.min(100, (used / max) * 100) : 0;
  const level = pct >= 95 ? 'full' : pct >= 80 ? 'warn' : '';
  return (
    <div className="px-4 py-3">
      <div className="flex justify-between text-xs text-gray-500 mb-1.5">
        <span>{humanBytes(used)} of {humanBytes(max)}</span>
        <span>{Math.round(pct)}%</span>
      </div>
      <div className="quota-track"><div className={`quota-fill ${level}`} style={{ width: `${pct}%` }} /></div>
      <div className="mt-1.5 text-[11px] text-gray-400">
        {quota.usage?.files || 0} file{(quota.usage?.files || 0) === 1 ? '' : 's'}
        {quota.limits?.source?.max_storage ? ` · limit set per ${quota.limits.source.max_storage}` : ''}
      </div>
      {/* Binned files still occupy their bytes. Saying so here is the
          difference between "delete things to free space" working and not. */}
      {Number(quota.usage?.binned_bytes) > 0 && (
        <button onClick={onBin}
                className="mt-1 text-[11px] text-[var(--accent)] hover:underline">
          {humanBytes(quota.usage.binned_bytes)} of that is in the bin
        </button>
      )}
    </div>
  );
}

function Empty({ onUpload }) {
  return (
    <div className="py-20 text-center">
      <div className="mx-auto w-12 h-12 rounded-xl bg-gray-100 flex items-center justify-center text-gray-400">
        <Icon name="folder" className="w-6 h-6" />
      </div>
      <p className="mt-4 text-sm text-gray-500">This folder is empty.</p>
      <p className="mt-1 text-xs text-gray-400">Drag files here, or use the Upload button.</p>
      {onUpload && <button className="btn mt-4" onClick={onUpload}><Icon name="upload" /> Upload a file</button>}
    </div>
  );
}

function Spinner({ className = 'w-4 h-4' }) {
  return <span className="spin inline-flex"><Icon name="spinner" className={className} /></span>;
}
