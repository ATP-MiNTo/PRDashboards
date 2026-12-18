'use client';

import { useState } from 'react';
import { useCheckUpdate, usePauseUpdate, useUpdate } from '@/api/queries';
import type { UpdateState } from '@/api/client';
import { RelativeTime } from '../CommandTable/RelativeTime';
import settings from '../Settings/Settings.module.css';
import styles from './Update.module.css';
import { INSTALLING_TEXT, UpdateDialog } from './UpdateDialog';

export const PAUSED_TEXT = 'Paused until the next update is installed';

/** What the state says, in a sentence. */
export function statusText(u: UpdateState): string {
  switch (u.state) {
    case 'checking':
      return 'Checking for updates…';
    case 'none':
      return 'You are up to date.';
    case 'available':
      return `Version ${u.latest ?? ''} is available.`.replace('  ', ' ');
    case 'installing':
      return INSTALLING_TEXT;
    case 'error':
      return u.message || 'The update check failed.';
    default:
      return 'No check yet.';
  }
}

/**
 * The Updates section of the Settings, shown only in the desktop app: the version, the status, the
 * last check, a Check now button, whether the automatic checks are on, and what's new when an update
 * is available.
 */
export function UpdatesSection() {
  const update = useUpdate().data;
  const check = useCheckUpdate();
  const pause = usePauseUpdate();
  const [open, setOpen] = useState(false);
  if (!update?.supported) return null;
  const busy = update.state === 'checking' || update.state === 'installing' || check.isPending;
  return (
    <section className={settings.prefs} aria-label="Updates">
      <h3 className={settings.foldHead}>
        <span className={settings.eyebrow}>Updates</span>
      </h3>
      <p className={styles.line}>Version {update.current}</p>
      <p
        className={update.state === 'error' ? `${styles.line} ${styles.bad}` : styles.line}
        role={update.state === 'error' ? 'alert' : 'status'}
      >
        {statusText(update)}
      </p>
      {update.lastChecked && (
        <p className={settings.hint}>
          Last checked <RelativeTime iso={update.lastChecked} />
        </p>
      )}
      <div className={styles.row}>
        <button type="button" disabled={busy} onClick={() => check.mutate()}>
          Check now
        </button>
        {update.state === 'available' && (
          <button type="button" aria-haspopup="dialog" onClick={() => setOpen(true)}>
            See what&apos;s new
          </button>
        )}
      </div>
      <div className={styles.row}>
        <span>
          Automatic checks: <strong>{update.paused ? PAUSED_TEXT : 'On'}</strong>
        </span>
        {update.paused && (
          <button type="button" disabled={pause.isPending} onClick={() => pause.mutate(false)}>
            Resume
          </button>
        )}
      </div>
      {(check.isError || pause.isError) && (
        <p className={settings.error} role="alert">
          Could not reach the update service.
        </p>
      )}
      {open && <UpdateDialog onClose={() => setOpen(false)} />}
    </section>
  );
}
