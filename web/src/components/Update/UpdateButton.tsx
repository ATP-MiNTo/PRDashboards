'use client';

import { memo, useState } from 'react';
import { useUpdate } from '@/api/queries';
import headerStyles from '../Header/Header.module.css';
import { Icon } from '../Header/Icon';
import styles from './Update.module.css';
import { UpdateDialog } from './UpdateDialog';

/**
 * The "Update available" circle of the header, with a dot on it. It exists only in the desktop app
 * while an update is available, and opens the update dialog.
 */
export const UpdateButton = memo(function UpdateButton() {
  const update = useUpdate().data;
  const [open, setOpen] = useState(false);
  if (!update?.supported || update.state !== 'available') return null;
  const label = `Update available: version ${update.latest ?? ''}`.trim();
  return (
    <>
      <button
        type="button"
        className={`${headerStyles.ctlButton} ${styles.headerButton}`}
        aria-label={label}
        aria-haspopup="dialog"
        title="Update available"
        onClick={() => setOpen(true)}
      >
        <Icon>
          <path d="M12 4v11" />
          <path d="m7 11 5 5 5-5" />
          <path d="M5 20h14" />
        </Icon>
        <span className={styles.dot} aria-hidden="true" />
      </button>
      {open && <UpdateDialog onClose={() => setOpen(false)} />}
    </>
  );
});
