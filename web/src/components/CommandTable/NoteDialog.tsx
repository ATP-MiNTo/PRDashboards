import { useId, useState } from 'react';
import type { SnapshotPr } from '@/api/client';
import { useSaveNote } from '@/api/queries';
import { NOTE_MAX } from '@/lib/notes';
import { Modal } from '../Modal/Modal';
import modal from '../Modal/Modal.module.css';
import { useToast } from '../Toast/Toast';
import dialogs from './Dialogs.module.css';
import styles from './Notes.module.css';

/**
 * The editor of the note of one pull request. The note is plain text kept on the server.
 * Saving an empty text removes the note. A failed save toasts and keeps the dialog open with the text.
 */
export function NoteDialog({
  pr,
  note,
  onClose,
}: {
  pr: SnapshotPr;
  note: string | undefined;
  onClose: () => void;
}) {
  const titleId = useId();
  const fieldId = useId();
  const [text, setText] = useState(note ?? '');
  const save = useSaveNote();
  const toast = useToast();
  const submit = (value: string) =>
    save.mutate(
      { id: pr.id, text: value },
      {
        onSuccess: onClose,
        onError: () => toast.show('The note could not be saved. Try again.', 'error'),
      },
    );
  return (
    <Modal labelledBy={titleId} onClose={onClose} dismissible={!save.isPending}>
      <h3 id={titleId} className={modal.title}>
        Note on {pr.repo.nameWithOwner} #{pr.number}
      </h3>
      <p className={modal.subtitle}>{pr.title}</p>
      <label htmlFor={fieldId} className={dialogs.fieldLabel}>
        Note (private, kept on this computer)
      </label>
      <textarea
        id={fieldId}
        className={dialogs.textarea}
        value={text}
        maxLength={NOTE_MAX}
        placeholder="Write a note for yourself"
        autoFocus
        onChange={(e) => setText(e.target.value)}
      />
      <div className={modal.actions}>
        {note !== undefined && (
          <>
            <button
              type="button"
              className={styles.delete}
              disabled={save.isPending}
              onClick={() => submit('')}
            >
              Delete
            </button>
            <span className={styles.spacer} />
          </>
        )}
        <button type="button" className={modal.cancel} onClick={onClose}>
          Cancel
        </button>
        <button
          type="button"
          className={styles.save}
          disabled={save.isPending}
          onClick={() => submit(text)}
        >
          Save
        </button>
      </div>
    </Modal>
  );
}
