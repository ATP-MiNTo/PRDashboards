import { memo, useCallback, type Ref } from 'react';
import type { Snapshot } from '@/api/client';
import { useSnapshot } from '@/api/queries';
import type { Filter } from '@/lib/snapshot';
import { listStats, type ListStats, type ListView } from '@/lib/view';
import { TipButton } from '../Tip/TipButton';
import styles from './CommandTable.module.css';

interface Tile {
  key: keyof ListStats;
  label: string;
  /** The words of the compact summary in the header, where there is little room. */
  short: string;
  filter: Filter;
  /** What the number counts, shown on hover and keyboard focus and read as the description. */
  note: string;
  hl?: boolean;
  /** Tinted pastel red, for the tile that says something is stuck. */
  red?: boolean;
}

/** In this order, "Showing" first: the unfiltered list, then the statuses, then the stacks. */
export const TILES: Tile[] = [
  {
    key: 'showing',
    label: 'Showing',
    short: 'Showing',
    filter: 'all',
    note: 'Pull requests the list shows now: after Show, Hidden PRs, Size, repositories, search and the tile you picked.',
  },
  {
    key: 'ready',
    label: 'Ready to merge',
    short: 'Ready',
    filter: 'ready',
    hl: true,
    note: 'Pull requests that can merge now: not a draft, no conflicts, CI passing, no changes requested and enough approvals.',
  },
  {
    key: 'running',
    label: 'Running CI',
    short: 'CI',
    filter: 'running',
    note: 'Pull requests whose CI checks are still running. They count as Blocked too.',
  },
  {
    key: 'blocked',
    label: 'Blocked',
    short: 'Blocked',
    filter: 'blocked',
    red: true,
    note: 'Pull requests that cannot merge yet: read-only access, conflicts, CI failing or running, changes requested, missing approvals or review, or waiting on the pull request below in a stack.',
  },
  {
    key: 'draft',
    label: 'Draft',
    short: 'Draft',
    filter: 'draft',
    note: 'Pull requests still marked as draft.',
  },
  {
    key: 'stale',
    label: 'Stale',
    short: 'Stale',
    filter: 'stale',
    note: 'Pull requests whose last commit is more than three days old.',
  },
  {
    key: 'stacks',
    label: 'Stacks',
    short: 'Stacks',
    filter: 'stacks',
    note: 'Chains of pull requests that build on each other. A stack counts once, not its pull requests.',
  },
];

/** The class of a tile or compact button: its base, the red tint of Blocked, and the pressed state. */
function tileClass(
  base: string | undefined,
  pressed: string | undefined,
  red: string | undefined,
  t: Tile,
  on: boolean,
): string {
  const cls = [base];
  if (t.red) cls.push(red);
  if (on && t.filter !== 'all') cls.push(pressed);
  return cls.filter(Boolean).join(' ');
}

/** The numbers of the tiles for what the list shows, or undefined before the snapshot is there. */
export function useListStats(view: ListView): ListStats | undefined {
  return useSnapshot(useCallback((s: Snapshot) => listStats(s, view), [view])).data;
}

/** The name of a compact button: the visible word first, then the number, then what the tile counts. */
export function tileName(t: Tile, n: number): string {
  const long = t.label === t.short ? '' : `, ${t.label.charAt(0).toLowerCase()}${t.label.slice(1)}`;
  return `${t.short}: ${n}${long}`;
}

interface TilesProps {
  stats: ListStats;
  filter: Filter;
  onFilter: (f: Filter) => void;
}

/**
 * One strip of tiles: how many pull requests the list shows, how many are ready to merge, run CI,
 * are blocked, drafts or stale, and how many stacks there are, all for what the Show, hide and
 * search switches leave. A tile is a button that filters the list to its pull requests ("Showing"
 * lifts the filter). The strip wraps onto more rows when it is narrow.
 */
export const StatStrip = memo(function StatStrip({
  stats,
  filter,
  onFilter,
  stripRef,
}: TilesProps & { stripRef?: Ref<HTMLDivElement> }) {
  return (
    <div ref={stripRef} className={styles.stats} role="group" aria-label="Summary">
      {TILES.map((t) => {
        const on = filter === t.filter;
        return (
          <TipButton
            key={t.key}
            type="button"
            note={t.note}
            className={tileClass(styles.stat, styles.statOn, styles.statBlocked, t, on)}
            aria-pressed={on}
            onClick={() => onFilter(t.filter)}
          >
            <span className={styles.statTitle}>{t.label}</span>
            <span className={t.hl ? `${styles.statValue} ${styles.statHl}` : styles.statValue}>
              {stats[t.key]}
            </span>
          </TipButton>
        );
      })}
    </div>
  );
});

/**
 * The same tiles in a line, for the header pill once the strip has scrolled out of view. The same
 * buttons with the same filters; the name of each one says its number.
 */
export const CompactStats = memo(function CompactStats({ stats, filter, onFilter }: TilesProps) {
  return (
    <>
      {TILES.map((t) => {
        const on = filter === t.filter;
        return (
          <TipButton
            key={t.key}
            type="button"
            note={t.note}
            className={tileClass(styles.cs, styles.csOn, styles.csBlocked, t, on)}
            aria-pressed={on}
            aria-label={tileName(t, stats[t.key])}
            onClick={() => onFilter(t.filter)}
          >
            <span className={styles.csLabel} aria-hidden="true">
              {t.short}
            </span>{' '}
            <b
              className={t.hl ? `${styles.csValue} ${styles.csHl}` : styles.csValue}
              aria-hidden="true"
            >
              {stats[t.key]}
            </b>
          </TipButton>
        );
      })}
    </>
  );
});
