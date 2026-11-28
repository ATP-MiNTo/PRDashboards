import { describe, expect, it } from 'vitest';
import {
  M_UP_TO,
  SIZE_BUCKETS,
  SIZE_OPTIONS,
  S_UP_TO,
  XS_UP_TO,
  bucketOf,
  inSize,
  isSizeBucket,
} from './size';

const lines = (additions: number | null, deletions: number | null) => ({ additions, deletions });

describe('bucketOf', () => {
  it('keeps the thresholds in one place', () => {
    expect([XS_UP_TO, S_UP_TO, M_UP_TO]).toEqual([100, 2000, 5000]);
  });

  it.each([
    [0, 0, 'xs'],
    [60, 40, 'xs'],
    [100, 0, 'xs'],
    [101, 0, 's'],
    [50, 51, 's'],
    [2000, 0, 's'],
    [1000, 1000, 's'],
    [2001, 0, 'm'],
    [0, 5000, 'm'],
    [2500, 2500, 'm'],
    [5001, 0, 'l'],
    [0, 12000, 'l'],
    [5, null, 'xs'],
    [null, 150, 's'],
    [null, null, null],
  ] as const)('%s added, %s removed is %s', (a, d, want) => {
    expect(bucketOf(lines(a, d))).toBe(want);
  });
});

describe('inSize', () => {
  it('lists every pull request in All, also one of unknown size', () => {
    expect(inSize(lines(null, null), 'all')).toBe(true);
    expect(inSize(lines(9000, 0), 'all')).toBe(true);
  });

  it('lists a pull request of unknown size in no other step', () => {
    for (const b of SIZE_BUCKETS) expect(inSize(lines(null, null), b)).toBe(false);
  });

  it.each([
    [100, 'xs'],
    [101, 's'],
    [2000, 's'],
    [2001, 'm'],
    [5000, 'm'],
    [5001, 'l'],
  ] as const)('puts %s lines in exactly %s', (n, bucket) => {
    for (const b of SIZE_BUCKETS) expect(inSize(lines(n, 0), b)).toBe(b === bucket);
  });
});

describe('size options', () => {
  it('has five steps with hints, and validates stored values', () => {
    expect(SIZE_OPTIONS.map((o) => o.label)).toEqual([
      'All',
      '\u2264100',
      '\u22642000',
      '\u22645000',
      '5000+',
    ]);
    expect(SIZE_OPTIONS.map((o) => o.hint)).toEqual([
      'every pull request',
      'up to 100 lines changed',
      '101 to 2000 lines changed',
      '2001 to 5000 lines changed',
      'more than 5000 lines changed',
    ]);
    expect(isSizeBucket('l')).toBe(true);
    expect(isSizeBucket('huge')).toBe(false);
    expect(isSizeBucket(null)).toBe(false);
  });

  it('reads the buckets of the earlier tabs as unknown', () => {
    for (const old of ['small', 'medium', 'large']) expect(isSizeBucket(old)).toBe(false);
  });
});
