import { useEffect, useRef } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { getNotes, importNotes } from '@/api/client';
import { keys } from '@/api/queries';
import { LEGACY_NOTES_KEY, importChunks, importable, parseNotes } from '@/lib/notes';
import { readStored, removeStored } from '@/lib/storage';

/**
 * Sends the notes an older version kept in `localStorage` to the server, once. It waits for the
 * snapshot (the ids of the open pull requests), sends the notes of listed pull
 * requests the server has no note for in sequential requests of at most 100 notes and 48 KiB, and
 * removes the key only after the server accepted every one. A
 * failure leaves the key, and the next load tries again. It does not subscribe to the notes.
 */
export function useNoteImport(ids: readonly string[]) {
  const client = useQueryClient();
  const done = useRef(false);
  useEffect(() => {
    if (done.current || ids.length === 0) return;
    const raw = readStored(LEGACY_NOTES_KEY);
    done.current = true;
    if (raw === null) return;
    const local = parseNotes(raw);
    void (async () => {
      try {
        const server = await client.ensureQueryData({ queryKey: keys.notes, queryFn: getNotes });
        const mine = importable(local, server.notes, ids);
        // Sequential requests that fit the body limit; the last response holds every note.
        for (const chunk of importChunks(mine)) {
          client.setQueryData(keys.notes, await importNotes(chunk));
        }
        removeStored(LEGACY_NOTES_KEY);
      } catch {
        // The key stays, so the notes are sent on a later load.
      }
    })();
  }, [client, ids]);
}
