import type { HistorySummary, Tile } from '@/lib/history';
import cmd from '../CommandTable/CommandTable.module.css';
import styles from './History.module.css';

const TILES: { id: Tile; label: string; key: keyof HistorySummary; hl?: boolean }[] = [
  { id: 'total', label: 'Total PRs', key: 'total' },
  { id: 'requested', label: 'Requested', key: 'requested' },
  { id: 'mine', label: 'Mine', key: 'mine' },
  { id: 'tickets', label: 'Tickets', key: 'tickets' },
  { id: 'failed', label: 'Moves failed', key: 'failed', hl: true },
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
          <button
            key={t.id}
            type="button"
            className={on && t.id !== 'total' ? `${base} ${onCls}` : base}
            aria-pressed={on}
            onClick={() => onTile(t.id)}
          >
            <span className={title}>{t.label}</span>
            <span className={t.hl && !compact ? `${value} ${cmd.statHl}` : value}>
              {stats[t.key]}
            </span>
          </button>
        );
      })}
    </div>
  );
}
