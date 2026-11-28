import { describe, expect, it } from 'vitest';
import { SIZE_OPTIONS, bucketOf, inSize, isSizeBucket } from './size';

const lines = (additions: number | null, deletions: number | null) => ({ additions, deletions });

describe('bucketOf', () => {
  it.each([
    [0, 0, 'small'],
    [99, 0, 'small'],
    [60, 39, 'small'],
    [100, 0, 'medium'],
    [50, 50, 'medium'],
    [400, 0, 'medium'],
    [200, 200, 'medium'],
    [401, 0, 'large'],
    [0, 401, 'large'],
    [1000, 1000, 'large'],
    [5, null, 'small'],
    [null, 150, 'medium'],
    [null, null, null],
  ] as const)('%s added, %s removed is %s', (a, d, want) => {
    expect(bucketOf(lines(a, d))).toBe(want);
  });
});

describe('inSize', () => {
  it('lists every pull request in All, also one of unknown size', () => {
    expect(inSize(lines(null, null), 'all')).toBe(true);
    expect(inSize(lines(500, 0), 'all')).toBe(true);
  });

  it('lists a pull request of unknown size in no other tab', () => {
    for (const b of ['small', 'medium', 'large'] as const)
      expect(inSize(lines(null, null), b)).toBe(false);
  });

  it.each([
    [99, 'small'],
    [100, 'medium'],
    [400, 'medium'],
    [401, 'large'],
  ] as const)('puts %s lines in exactly %s', (n, bucket) => {
    for (const b of ['small', 'medium', 'large'] as const) {
      expect(inSize(lines(n, 0), b)).toBe(b === bucket);
    }
  });
});

describe('size options', () => {
  it('has four tabs with hints, and validates stored values', () => {
    expect(SIZE_OPTIONS.map((o) => o.label)).toEqual(['All', 'Small', 'Medium', 'Large']);
    expect(SIZE_OPTIONS.map((o) => o.hint)).toEqual([
      'every size',
      'under 100 lines changed',
      '100 to 400 lines changed',
      'over 400 lines changed',
    ]);
    expect(isSizeBucket('large')).toBe(true);
    expect(isSizeBucket('huge')).toBe(false);
    expect(isSizeBucket(null)).toBe(false);
  });
});
