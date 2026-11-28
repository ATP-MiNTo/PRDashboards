# Notes on pull requests

Status: Built. PRD: [PRD.md](../PRD.md). Spec: [TECH_SPEC.md](../TECH_SPEC.md) sections 6.2 and 11. Related: [command-table.md](command-table.md), [storage.md](storage.md), [dialog-and-popover.md](dialog-and-popover.md), [security.md](security.md).

## Purpose

A private note on a pull request, as the approved design has it: a square button on the card, a tooltip that previews the note, an editor dialog and a "Note" badge in the card's meta line. Notes are plain text kept in the local SQLite database, so every browser that opens the dashboard sees them. They are never sent to GitHub or Jira and are not part of the snapshot. This feature is not in the PRD or the spec.

## Data model

Table `pr_notes` ([migration 0008](../../server/internal/store/migrations/0008_pr_notes.sql)): `pr_id` (primary key, references `prs.id` with `ON DELETE CASCADE`, so removing an old pull request row removes its note), `body` (1 to 2000 characters, checked), `updated_at` (Unix seconds). A note is trimmed and never empty: saving an empty or blank text deletes the row. A note is dropped when its pull request is merged or closed: `SaveRefresh` runs `DELETE FROM pr_notes WHERE pr_id IN (SELECT value FROM json_each(?))` with the ids of `Refresh.Resolved`, inside its own transaction. `Notes` reads the notes of open pull requests only.

API schemas in [api/openapi.yaml](../../api/openapi.yaml): `Notes` (`{notes: {<pull request id>: text}}`) and `NoteUpdate` (`{text}`). The schemas carry no `maxLength`: the server checks 2000 characters after trimming (counted in runes) and answers 422, which the schema validation (400) could not.

Legacy: older versions kept the notes in the `localStorage` key `prd-notes`. They are imported once (flow 5) and the key is removed.

## Code map

- [server/internal/store/notes.go](../../server/internal/store/notes.go): `Notes` (one SELECT, open pull requests only), `SetNote` (one write transaction, `ErrNotFound` for a pull request that is unknown or not open, blank text deletes, else upsert), `ImportNotes` (one set-based insert that skips unknown or closed pull requests and keeps existing notes). The prune is in `SaveRefresh` in [refresh.go](../../server/internal/store/refresh.go).
- [server/internal/api/handlers_notes.go](../../server/internal/api/handlers_notes.go): `GetNotes`, `PutPrNote`, `ImportNotes`. They never touch the poller, so a note write triggers no relink and no refresh. The text of a note is never logged.
- [web/src/lib/notes.ts](../../web/src/lib/notes.ts): the pure helpers `parseNotes` (legacy value), `importable`, `importChunks`, `notePreview` and the constants `LEGACY_NOTES_KEY`, `NOTE_PREVIEW` (60), `NOTE_MAX` (2000), `NO_NOTES`.
- [web/src/api/client.ts](../../web/src/api/client.ts): `getNotes`, `putNote`, `importNotes`. [queries.ts](../../web/src/api/queries.ts): `keys.notes`, `useNotes` (a plain query, no polling), `useSaveNote` (a mutation that stores the response with `setQueryData`; it invalidates nothing).
- [NoteButton.tsx](../../web/src/components/CommandTable/NoteButton.tsx): the square ghost button (32px) with a document-plus icon (a filled document when the pull request has a note), inside a [Tip](../../web/src/components/Tip/Tip.tsx). [NoteDialog.tsx](../../web/src/components/CommandTable/NoteDialog.tsx): the editor in the shared [Modal](../../web/src/components/Modal/Modal.tsx), which saves through `useSaveNote`. [useNoteImport.ts](../../web/src/components/CommandTable/useNoteImport.ts): the one-time import. [Notes.module.css](../../web/src/components/CommandTable/Notes.module.css).
- [List.tsx](../../web/src/components/CommandTable/List.tsx) reads the notes once (`useNotes`) and passes `notes[id]`, a string, to each [Card.tsx](../../web/src/components/CommandTable/Card.tsx), which places the button in the first cell of the controls row, before the Hide checkbox, and the "Note" badge in the meta line. A save changes only the cards whose note changed.

## Key flows

1. Without a note the button is a ghost square, named "Add a note to #N", and its tooltip says "Add a note". With a note it is a primary outline with a dot (the indicator), named "Edit the note on #N: <preview>", and its tooltip shows the first 60 characters of the note (`notePreview`).
2. The button opens "Note on <owner/repo> #N" with the pull request title, a textarea (plain text, `maxLength` 2000), Cancel and Save, and Delete when a note exists. Save calls `PUT /api/prs/{id}/note` with the text; Delete (or saving an empty text) sends an empty text. The response is the full map and replaces the query cache, so there is no second request and the snapshot is not refetched. While the request is out the buttons are disabled and the dialog cannot be dismissed. Cancel and Escape change nothing.
3. A failed save shows the toast "The note could not be saved. Try again." and keeps the dialog open with the text, so it is not lost.
4. `GET /api/notes` reads SQLite only. The notes of a pull request that was merged or closed are deleted by the refresh that sees it resolved, and are not returned while the pull request is not open.
5. Import, once per page load while the key exists: when the snapshot lists pull requests and `localStorage` has `prd-notes`, `useNoteImport` reads the server notes (`ensureQueryData`), keeps the stored notes whose pull request is in the snapshot and has no server note (`importable`), sends them with `PUT /api/notes` in sequential chunks (`importChunks`: at most 100 notes and 48 KiB of JSON each, under the 64 KiB body limit), puts each response in the cache (the last holds every note; no request when there is nothing to send) and removes `prd-notes` only after every chunk succeeded. A failure keeps the key and the next load tries again (the server keeps notes it already has, so a repeat is harmless). Stored notes of pull requests that are gone are discarded with the key. Storage access goes through `readStored` and `removeStored` in [storage.ts](../../web/src/lib/storage.ts), which never throw.

## Outside calls

None. Every notes endpoint reads or writes SQLite only. A note write wakes neither the poller nor Jira.

## Rules and invariants

- Notes are rendered as text, never as HTML (`dangerouslySetInnerHTML` is not used); the tooltip is a `data-tip` attribute and the button's accessible name carries the same text.
- Writes go through the generated router and its middleware (session, CSRF, Origin, body size, schema, write rate limit). `PUT /api/prs/{id}/note` answers 404 for an unknown or not open pull request and 422 for a text over 2000 characters after trimming.
- The text of a note is never logged, in the server or the browser.
- One SELECT reads all notes; the prune and the import are set-based, in one transaction each. No loop of queries.
- Notes are not in the snapshot, so a note write triggers no `Relink` and no refresh.
- Classes only: no `style` attribute.

## Tests

- [notes_test.go](../../server/internal/store/notes_test.go): store, replace, blank delete, unknown and not open pull requests, the cascade, open-only read, the prune by `SaveRefresh`, the import keeping existing notes. [store_test.go](../../server/internal/store/store_test.go) pins the table and the migration count.
- [notes_api_test.go](../../server/internal/api/notes_api_test.go): store and read, delete with blank text, 404, 422, 403 without CSRF, 401 without a session, the bulk import, and that no relink, refresh or reschedule happens.
- [notes.test.ts](../../web/src/lib/notes.test.ts): parsing bad input, `importable`, the preview. [client.test.ts](../../web/src/api/client.test.ts) and [queries.test.tsx](../../web/src/api/queries.test.tsx): the requests and `useSaveNote` replacing the cache without invalidating.
- [Notes.test.tsx](../../web/src/components/CommandTable/Notes.test.tsx): adding a note (preview, badge, request, no extra fetch), editing, Cancel, Delete, a failed save keeping the dialog, and the import (sent once, key removed after success, kept on failure, nothing to send, blocked storage).
