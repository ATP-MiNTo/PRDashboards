import type { SnapshotPr } from '@/api/client';
import { sizeOf } from './sort';

/**
 * The Size pill above the list: pull requests by lines changed (additions plus deletions). `all`
 * lists everything; the others are bands of lines changed, from `xs` (the smallest) to `l`.
 */
export type SizeBucket = 'all' | 'xs' | 's' | 'm' | 'l';

/** Up to this many lines changed (inclusive) a pull request is extra small. */
export const XS_UP_TO = 100;
/** Up to this many (inclusive) it is small. */
export const S_UP_TO = 2000;
/** Up to this many (inclusive) it is medium, above it large. */
export const M_UP_TO = 5000;

export const DEFAULT_SIZE: SizeBucket = 'all';

/** The buckets that hold pull requests, in the order the pill turns through them. */
export const SIZE_BUCKETS = ['xs', 's', 'm', 'l'] as const;
export type SizeBand = (typeof SIZE_BUCKETS)[number];

export function isSizeBucket(v: unknown): v is SizeBucket {
  return v === 'all' || v === 'xs' || v === 's' || v === 'm' || v === 'l';
}

export interface SizeOption {
  id: SizeBucket;
  label: string;
  /** What the step lists, for the hint. */
  hint: string;
}

export const SIZE_OPTIONS: readonly SizeOption[] = [
  { id: 'all', label: 'All', hint: 'every pull request' },
  { id: 'xs', label: `\u2264${XS_UP_TO}`, hint: `up to ${XS_UP_TO} lines changed` },
  { id: 's', label: `\u2264${S_UP_TO}`, hint: `${XS_UP_TO + 1} to ${S_UP_TO} lines changed` },
  { id: 'm', label: `\u2264${M_UP_TO}`, hint: `${S_UP_TO + 1} to ${M_UP_TO} lines changed` },
  { id: 'l', label: `${M_UP_TO}+`, hint: `more than ${M_UP_TO} lines changed` },
];

type Sized = Pick<SnapshotPr, 'additions' | 'deletions'>;

/** The bucket of a pull request, or null when the snapshot does not say how big it is (only All lists it). */
export function bucketOf(pr: Sized): SizeBand | null {
  if (pr.additions == null && pr.deletions == null) return null;
  const n = sizeOf(pr);
  return n <= XS_UP_TO ? 'xs' : n <= S_UP_TO ? 's' : n <= M_UP_TO ? 'm' : 'l';
}

export function inSize(pr: Sized, bucket: SizeBucket): boolean {
  return bucket === 'all' || bucketOf(pr) === bucket;
}
