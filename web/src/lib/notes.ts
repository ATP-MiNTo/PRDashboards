/** Notes on pull requests: plain text kept on the server, keyed by the pull request id. */

/** Older versions kept the notes in this `localStorage` key. They are sent to the server once. */
export const LEGACY_NOTES_KEY = 'prd-notes';
/** The tooltip of a note shows this many characters. */
export const NOTE_PREVIEW = 60;
/** The most a note can hold. */
export const NOTE_MAX = 2000;

export type Notes = Readonly<Record<string, string>>;

export const NO_NOTES: Notes = {};

/** The notes in a legacy stored JSON object. Anything that is not an object of non-empty strings is dropped. */
export function parseNotes(raw: string | null): Notes {
  if (raw === null) return NO_NOTES;
  let v: unknown;
  try {
    v = JSON.parse(raw);
  } catch {
    return NO_NOTES;
  }
  if (typeof v !== 'object' || v === null || Array.isArray(v)) return NO_NOTES;
  const entries: [string, string][] = [];
  for (const [id, text] of Object.entries(v)) {
    if (typeof text === 'string' && text.trim() !== '') entries.push([id, text.slice(0, NOTE_MAX)]);
  }
  return Object.fromEntries(entries);
}

/**
 * The browser notes worth sending to the server: the ones whose pull request is in the snapshot and
 * that the server has no note for.
 */
export function importable(
  local: Notes,
  server: Notes,
  existing: readonly string[],
): Record<string, string> {
  const ids = new Set(existing);
  return Object.fromEntries(
    Object.entries(local).filter(([id]) => ids.has(id) && !Object.hasOwn(server, id)),
  );
}

/** The first characters of a note, for its tooltip. */
export function notePreview(text: string): string {
  return text.trim().slice(0, NOTE_PREVIEW);
}

/** The most notes one import request holds. */
export const IMPORT_MAX_NOTES = 100;
/** The most JSON bytes one import request holds, under the 64 KiB body limit of the server. */
export const IMPORT_MAX_BYTES = 48 * 1024;

const bytes = new TextEncoder();

/** Splits notes into requests of at most `IMPORT_MAX_NOTES` entries and `IMPORT_MAX_BYTES` bytes of JSON. */
export function importChunks(notes: Record<string, string>): Record<string, string>[] {
  const chunks: Record<string, string>[] = [];
  let cur: Record<string, string> = {};
  let count = 0;
  let size = 0;
  for (const [id, text] of Object.entries(notes)) {
    const entry = bytes.encode(JSON.stringify({ [id]: text })).length;
    if (count > 0 && (count >= IMPORT_MAX_NOTES || size + entry > IMPORT_MAX_BYTES)) {
      chunks.push(cur);
      cur = {};
      count = 0;
      size = 0;
    }
    cur[id] = text;
    count++;
    size += entry;
  }
  if (count > 0) chunks.push(cur);
  return chunks;
}
