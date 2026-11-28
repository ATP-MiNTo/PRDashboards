import type { SnapshotPr } from '@/api/client';
import { sizeOf } from './sort';

/** Size tabs above the list: pull requests by lines changed (additions plus deletions). */
export type SizeBucket = 'all' | 'small' | 'medium' | 'large';

/** Below this many lines changed a pull request is small. */
export const SMALL_BELOW = 100;
/** Up to this many (inclusive) it is medium, above it large. */
export const MEDIUM_UP_TO = 400;

export const DEFAULT_SIZE: SizeBucket = 'all';

export function isSizeBucket(v: unknown): v is SizeBucket {
  return v === 'all' || v === 'small' || v === 'medium' || v === 'large';
}

export interface SizeOption {
  id: SizeBucket;
  label: string;
  /** The threshold, for the tooltip. */
  hint: string;
}

export const SIZE_OPTIONS: readonly SizeOption[] = [
  { id: 'all', label: 'All', hint: 'every size' },
  { id: 'small', label: 'Small', hint: `under ${SMALL_BELOW} lines changed` },
  { id: 'medium', label: 'Medium', hint: `${SMALL_BELOW} to ${MEDIUM_UP_TO} lines changed` },
  { id: 'large', label: 'Large', hint: `over ${MEDIUM_UP_TO} lines changed` },
];

type Sized = Pick<SnapshotPr, 'additions' | 'deletions'>;

/** The bucket of a pull request, or null when the snapshot does not say how big it is (only All lists it). */
export function bucketOf(pr: Sized): Exclude<SizeBucket, 'all'> | null {
  if (pr.additions == null && pr.deletions == null) return null;
  const n = sizeOf(pr);
  return n < SMALL_BELOW ? 'small' : n <= MEDIUM_UP_TO ? 'medium' : 'large';
}

export function inSize(pr: Sized, bucket: SizeBucket): boolean {
  return bucket === 'all' || bucketOf(pr) === bucket;
}
