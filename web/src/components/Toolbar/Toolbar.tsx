import { memo } from 'react';
import { SORT_OPTIONS, type SortKey } from '@/lib/sort';
import type { ShowMode } from '@/lib/show';
import type { SizeBucket } from '@/lib/size';
import type { HideMode, SizeCounts } from '@/lib/view';
import {
  FilterBar,
  HintLines,
  SHOW_OPTIONS,
  showSection,
  sizeSection,
  useSortSection,
} from './FilterBar';
import { RollSwitch, type RollOption } from './RollSwitch';
import styles from './Toolbar.module.css';

export { SHOW_OPTIONS };

const HIDE_OPTIONS: RollOption<HideMode>[] = [
  { id: 'visible', label: 'Visible' },
  { id: 'all', label: 'All' },
  { id: 'hidden', label: 'Hidden' },
];

const LEGEND: { id: string; label: string; hint?: string }[] = [
  { id: 'mine', label: 'Mine', hint: 'Assigned to you or opened by you' },
  { id: 'reviewer', label: 'Review requested' },
  { id: 'stack', label: 'Stack' },
];

const HIDE_HINT = (
  <HintLines
    lines={[
      { name: 'Visible', text: 'hidden PRs left out' },
      { name: 'All', text: 'hidden PRs dimmed' },
      { name: 'Hidden', text: 'only PRs you hid' },
    ]}
    note="Click to turn to the next state."
  />
);

const legend = (
  <ul className={styles.legend} aria-label="Legend">
    {LEGEND.map((l) => (
      <li key={l.id} className={styles.legendItem} title={l.hint}>
        <span className={`${styles.legendDot} ${styles[`dot_${l.id}`]}`} aria-hidden="true" />
        {l.label}
      </li>
    ))}
  </ul>
);

export interface ToolbarProps {
  size: SizeBucket;
  onSize: (size: SizeBucket) => void;
  /** Pull requests each size step lists, for the badge of the Size pill. */
  sizeCounts: SizeCounts;
  sort: SortKey;
  reversed: boolean;
  onSort: (key: SortKey) => void;
  onReverse: () => void;
  show: ShowMode;
  onShow: (show: ShowMode) => void;
  /** Pull requests each Show state lists, across the whole snapshot, for the badge. */
  showCounts: Record<ShowMode, number>;
  mode: HideMode;
  onMode: (mode: HideMode) => void;
  /** Pull requests each hide mode would show, for the badge. */
  counts: Record<HideMode, number>;
}

/** The filter bar of the list: Size, Sort, Show and Hidden PRs, and the legend at the right. */
export const Toolbar = memo(function Toolbar({
  size,
  onSize,
  sizeCounts,
  sort,
  reversed,
  onSort,
  onReverse,
  show,
  onShow,
  showCounts,
  mode,
  onMode,
  counts,
}: ToolbarProps) {
  const sortSection = useSortSection({
    options: SORT_OPTIONS,
    value: sort,
    reversed,
    onSort: (key) => onSort(key as SortKey),
    onReverse,
  });
  const sections = [
    sizeSection(size, onSize, sizeCounts),
    sortSection,
    showSection(show, onShow, showCounts[show]),
    {
      id: 'hidden',
      title: 'Hidden PRs',
      hint: HIDE_HINT,
      control: (
        <div className={styles.switchBox}>
          <RollSwitch
            name="Hidden PRs"
            options={HIDE_OPTIONS}
            value={mode}
            onChange={onMode}
            count={counts[mode]}
          />
        </div>
      ),
    },
  ];
  return <FilterBar sections={sections} trailing={legend} />;
});
