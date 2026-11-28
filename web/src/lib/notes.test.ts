import { describe, expect, it } from 'vitest';
import {
  IMPORT_MAX_BYTES,
  IMPORT_MAX_NOTES,
  NOTE_MAX,
  importChunks,
  importable,
  notePreview,
  parseNotes,
} from './notes';

describe('parseNotes', () => {
  it('reads an object of strings and drops everything else', () => {
    expect(parseNotes('{"a":"one","b":2,"c":"  ","d":null,"e":"two"}')).toEqual({
      a: 'one',
      e: 'two',
    });
  });

  it('reads nothing from a missing, broken or wrongly shaped value', () => {
    expect(parseNotes(null)).toEqual({});
    expect(parseNotes('{broken')).toEqual({});
    expect(parseNotes('["a"]')).toEqual({});
    expect(parseNotes('"text"')).toEqual({});
    expect(parseNotes('null')).toEqual({});
  });

  it('keeps a key like __proto__ as plain data', () => {
    const notes = parseNotes('{"__proto__":"x"}');
    expect(Object.keys(notes)).toEqual(['__proto__']);
    expect(({} as Record<string, unknown>).x).toBeUndefined();
  });

  it('cuts a stored note that is too long', () => {
    const notes = parseNotes(JSON.stringify({ a: 'x'.repeat(NOTE_MAX + 50) }));
    expect(notes.a).toHaveLength(NOTE_MAX);
  });
});

describe('importable', () => {
  it('keeps the notes of listed pull requests that the server has no note for', () => {
    const local = { a: 'one', b: 'two', gone: 'old', c: 'three' };
    expect(importable(local, { b: 'server' }, ['a', 'b', 'c'])).toEqual({ a: 'one', c: 'three' });
  });

  it('is empty when nothing is listed yet', () => {
    expect(importable({ a: 'one' }, {}, [])).toEqual({});
  });
});

describe('notePreview', () => {
  it('is the first 60 characters of the trimmed note', () => {
    expect(notePreview('  short  ')).toBe('short');
    expect(notePreview('a'.repeat(100))).toBe('a'.repeat(60));
  });
});

describe('importChunks', () => {
  it('is empty for no notes and one chunk for a few', () => {
    expect(importChunks({})).toEqual([]);
    expect(importChunks({ a: 'x', b: 'y' })).toEqual([{ a: 'x', b: 'y' }]);
  });

  it('keeps every chunk under the entry and byte limits and loses nothing', () => {
    const big = Object.fromEntries(
      Array.from({ length: 500 }, (_, i) => [`PR_${i}`, 'é'.repeat(NOTE_MAX)]),
    );
    const chunks = importChunks(big);
    expect(chunks.length).toBeGreaterThan(5);
    for (const c of chunks) {
      expect(Object.keys(c).length).toBeLessThanOrEqual(IMPORT_MAX_NOTES);
      expect(new TextEncoder().encode(JSON.stringify({ notes: c })).length).toBeLessThan(
        IMPORT_MAX_BYTES + 100,
      );
    }
    expect(Object.assign({}, ...chunks)).toEqual(big);
  });

  it('splits by count for many small notes', () => {
    const many = Object.fromEntries(Array.from({ length: 250 }, (_, i) => [`P${i}`, 'n']));
    expect(importChunks(many).map((c) => Object.keys(c).length)).toEqual([100, 100, 50]);
  });
});
