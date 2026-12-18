'use client';

import { useId } from 'react';
import { ApiError } from '@/api/client';
import { useInstallUpdate, usePauseUpdate, useUpdate } from '@/api/queries';
import { describeProblem } from '@/lib/problems';
import { Modal } from '../Modal/Modal';
import modal from '../Modal/Modal.module.css';
import { ModalHead } from '../Modal/ModalHead';
import { TipButton } from '../Tip/TipButton';
import { useToast } from '../Toast/Toast';
import styles from './Update.module.css';

export const NOT_INSTALLABLE_HINT =
  "Quit HomeBase's copy and open PR Dashboards on its own to install this update.";
export const PAUSE_NOTE =
  'Stops automatic checks until you install the next update. Check now still works.';
export const INSTALLING_TEXT = 'Installing… the app will restart';

/** "2.14.0" and, when the notes have one, " · 2026-12-20". */
const heading = (version: string, date: string) => (date ? `${version} · ${date}` : version);

/**
 * What the update brings, and the choices: update and restart, pause the automatic checks, or
 * later. The notes come from the server as plain text and are only ever rendered as text. While the
 * install runs the dialog stays open and says so.
 */
export function UpdateDialog({ onClose }: { onClose: () => void }) {
  const titleId = useId();
  const hintId = useId();
  const update = useUpdate().data;
  const install = useInstallUpdate();
  const pause = usePauseUpdate();
  const toast = useToast();
  if (!update) return null;

  const installing = update.state === 'installing' || install.isPending;
  const canInstall = update.installable && update.state === 'available' && !installing;

  const onInstall = () =>
    install.mutate(undefined, {
      onError: (e) =>
        toast.show(describeProblem(e instanceof ApiError ? e.code : undefined), 'error'),
    });
  const onPause = () =>
    pause.mutate(true, {
      onSuccess: onClose,
      onError: (e) =>
        toast.show(describeProblem(e instanceof ApiError ? e.code : undefined), 'error'),
    });

  return (
    <Modal labelledBy={titleId} onClose={onClose} dismissible={!installing}>
      <ModalHead
        titleId={titleId}
        title={update.latest ? `Update to ${update.latest}` : 'Update'}
        closeLabel="Close"
        onClose={onClose}
      />
      <p className={modal.subtitle}>You have {update.current}</p>
      {update.entries.length > 0 && (
        <div className={styles.notes}>
          {update.entries.map((entry) => (
            <section key={entry.version} className={styles.entry}>
              <h4 className={styles.entryHead}>{heading(entry.version, entry.date)}</h4>
              {entry.groups.map((group, i) => (
                <div key={`${group.title}-${i}`} className={styles.group}>
                  {group.title && <h5 className={styles.groupHead}>{group.title}</h5>}
                  <ul className={styles.items}>
                    {group.items.map((item, j) => (
                      <li key={j}>{item}</li>
                    ))}
                  </ul>
                </div>
              ))}
            </section>
          ))}
        </div>
      )}
      {installing && (
        <p className={styles.status} role="status">
          {INSTALLING_TEXT}
        </p>
      )}
      <div className={modal.actions}>
        {!update.installable && (
          <p id={hintId} className={modal.hint}>
            {NOT_INSTALLABLE_HINT}
          </p>
        )}
        <button type="button" className={modal.cancel} disabled={installing} onClick={onClose}>
          Later
        </button>
        <TipButton
          type="button"
          className={modal.cancel}
          note={PAUSE_NOTE}
          disabled={installing || pause.isPending}
          onClick={onPause}
        >
          Pause auto-update
        </TipButton>
        <button
          type="button"
          className={styles.primary}
          disabled={!canInstall}
          aria-describedby={update.installable ? undefined : hintId}
          onClick={onInstall}
        >
          Update and restart
        </button>
      </div>
    </Modal>
  );
}
