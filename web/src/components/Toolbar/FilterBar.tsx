import { Fragment, useMemo, useState, type ReactNode } from 'react';
import type { SortChoice } from '@/lib/sort';
import { SIZE_OPTIONS, type SizeBucket } from '@/lib/size';
import type { ShowMode } from '@/lib/show';
import type { SizeCounts } from '@/lib/view';
import { Hint } from './Hint';
import { RollSwitch, type RollOption } from './RollSwitch';
import styles from './Toolbar.module.css';

export const SHOW_OPTIONS: RollOption<ShowMode>[] = [
  { id: 'all', label: 'All' },
  { id: 'mine', label: 'Mine', tone: 'green' },
  { id: 'review', label: 'To review', tone: 'red' },
];

const SIZE_ROLL: readonly RollOption<SizeBucket>[] = SIZE_OPTIONS;

/** One line of a hint: the option in bold, then what it does. */
export interface HintLine {
  name: string;
  text: string;
}

/** The body of a section's hint: a bullet per option and an optional closing note. */
export function HintLines({ lines, note }: { lines: readonly HintLine[]; note?: string }) {
  return (
    <>
      {lines.map((l) => (
        <span key={l.name}>
          <b>{l.name}</b> {l.text}
        </span>
      ))}
      {note && <span className={styles.hintNote}>{note}</span>}
    </>
  );
}

/** A section of the filter bar: its name (with the hint listing its options) above its controls. */
export interface FilterSection {
  id: string;
  title: string;
  hint: ReactNode;
  control: ReactNode;
}

/**
 * The filter bar of the list and of the History view: sections side by side, each one a line with
 * its name (hover or focus it for the options) and a line with its controls, a thin divider
 * between them. `trailing` sits at the right end (the legend of the list). The row wraps on narrow
 * screens, where the dividers are hidden.
 */
export function FilterBar({
  sections,
  trailing,
}: {
  sections: readonly FilterSection[];
  trailing?: ReactNode;
}) {
  return (
    <div className={styles.toolrow}>
      <div className={styles.sections}>
        {sections.map((s, i) => (
          <Fragment key={s.id}>
            {i > 0 && <span className={styles.vline} aria-hidden="true" />}
            <div className={styles.section}>
              <Hint label={s.title}>{s.hint}</Hint>
              <div className={styles.sectionControls}>{s.control}</div>
            </div>
          </Fragment>
        ))}
      </div>
      {trailing}
    </div>
  );
}

const SIZE_HINT = (
  <HintLines
    lines={SIZE_OPTIONS.map((o) => ({ name: o.label, text: o.hint }))}
    note="Click to turn to the next step. Right-click or Escape goes back to All."
  />
);

/** The Size section: one pill that turns through the steps and shows how many pull requests the current one lists. */
export function sizeSection(
  value: SizeBucket,
  onChange: (size: SizeBucket) => void,
  counts: SizeCounts,
): FilterSection {
  return {
    id: 'size',
    title: 'Size',
    hint: SIZE_HINT,
    control: (
      <div className={styles.sizeBox}>
        <RollSwitch
          name="Size"
          options={SIZE_ROLL}
          value={value}
          onChange={onChange}
          count={counts[value]}
          resetTo="all"
        />
      </div>
    ),
  };
}

const SHOW_HINT = (
  <HintLines
    lines={[
      { name: 'All', text: 'everything' },
      { name: 'Mine', text: 'assigned to you or opened by you' },
      { name: 'To review', text: 'waiting on your review' },
    ]}
    note="Click to turn to the next state."
  />
);

/** The Show section: the role switch with the number of pull requests it lists. */
export function showSection(
  show: ShowMode,
  onShow: (show: ShowMode) => void,
  count: number,
): FilterSection {
  return {
    id: 'show',
    title: 'Show',
    hint: SHOW_HINT,
    control: (
      <div className={styles.switchBox}>
        <RollSwitch
          name="Show"
          options={SHOW_OPTIONS}
          value={show}
          onChange={onShow}
          count={count}
        />
      </div>
    ),
  };
}

interface SortControlsProps {
  options: readonly SortChoice[];
  value: string;
  reversed: boolean;
  onSort: (key: string) => void;
  onReverse: () => void;
}

/** The sort select and the square button that reverses it. */
function SortControls({ options, value, reversed, onSort, onReverse }: SortControlsProps) {
  // The arrow plays its swing only after a click, not when the page first draws it.
  const [swung, setSwung] = useState(false);
  const arrow = [styles.arrow, reversed ? styles.arrowDown : styles.arrowUp];
  if (swung) arrow.push(styles.arrowSwing);
  return (
    <>
      <select
        className={styles.select}
        aria-label="Sort"
        value={value}
        onChange={(e) => onSort(e.target.value)}
      >
        {options.map((o) => (
          <option key={o.value} value={o.value}>
            {o.label}
          </option>
        ))}
      </select>
      <button
        type="button"
        className={styles.square}
        aria-label="Reverse sort order"
        aria-pressed={reversed}
        onClick={() => {
          setSwung(true);
          onReverse();
        }}
      >
        <svg
          className={styles.sortIcon}
          width="16"
          height="16"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          strokeWidth="2"
          strokeLinecap="round"
          strokeLinejoin="round"
          aria-hidden="true"
          focusable="false"
        >
          <g className={arrow.join(' ')}>
            <path d="M12 19V5M6 11l6-6 6 6" />
          </g>
        </svg>
      </button>
    </>
  );
}

/** The Sort section for a list of options. The hint names each option and the reverse button. */
export function useSortSection(props: SortControlsProps): FilterSection {
  const { options, value, reversed, onSort, onReverse } = props;
  const hint = useMemo(
    () => (
      <HintLines
        lines={[
          ...options.map((o) => ({ name: o.label, text: o.hint })),
          { name: 'Arrow button', text: 'flips the direction' },
        ]}
      />
    ),
    [options],
  );
  return {
    id: 'sort',
    title: 'Sort',
    hint,
    control: (
      <SortControls
        options={options}
        value={value}
        reversed={reversed}
        onSort={onSort}
        onReverse={onReverse}
      />
    ),
  };
}
