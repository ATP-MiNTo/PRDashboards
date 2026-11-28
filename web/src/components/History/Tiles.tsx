import type { HistorySummary, Tile } from '@/lib/history';
import { TipButton } from '../Tip/TipButton';
import cmd from '../CommandTable/CommandTable.module.css';
import styles from './History.module.css';

const TILES: { id: Tile; label: string; key: keyof HistorySummary; note: string; hl?: boolean }[] =
  [
    {
      id: 'total',
      label: 'Total PRs',
      key: 'total',
      note: 'Pull requests merged in this range that match Size, Show and the search. Click to lift the tile filter.',
    },
    {
      id: 'requested',
      label: 'Requested',
      key: 'requested',
      note: 'Merged pull requests you were asked to review.',
    },
    {
      id: 'mine',
      label: 'Mine',
      key: 'mine',
      note: 'Merged pull requests assigned to you or opened by you.',
    },
    {
      id: 'tickets',
      label: 'Tickets',
      key: 'tickets',
      note: 'Distinct Jira tickets linked to these pull requests. Click to list the pull requests that have one.',
    },
    {
      id: 'failed',
      label: 'Moves failed',
      key: 'failed',
      hl: true,
      note: 'Merged pull requests where moving a Jira ticket failed. Click to list them.',
    },
  ];

/**
 * The summary strip of the History view: the same glass tiles as the list's stat strip. A tile is a
 * button that filters the list to its pull requests ("Total PRs" lifts the filter). `compact` draws
 * the same five numbers in one row, for the bar that sticks under the header.
 */
export function Tiles({
  stats,
  tile,
  onTile,
  label,
  compact = false,
}: {
  stats: HistorySummary;
  tile: Tile;
  onTile: (t: Tile) => void;
  label: string;
  compact?: boolean;
}) {
  return (
    <div className={compact ? styles.compact : cmd.stats} role="group" aria-label={label}>
      {TILES.map((t) => {
        const on = tile === t.id;
        const base = compact ? styles.compactTile : cmd.stat;
        const onCls = compact ? styles.compactOn : cmd.statOn;
        const title = compact ? styles.compactTitle : cmd.statTitle;
        const value = compact ? styles.compactValue : cmd.statValue;
        return (
          <TipButton
            key={t.id}
            type="button"
            note={t.note}
            className={on && t.id !== 'total' ? `${base} ${onCls}` : base}
            aria-pressed={on}
            onClick={() => onTile(t.id)}
          >
            <span className={title}>{t.label}</span>
            <span className={t.hl && !compact ? `${value} ${cmd.statHl}` : value}>
              {stats[t.key]}
            </span>
          </TipButton>
        );
      })}
    </div>
  );
}
