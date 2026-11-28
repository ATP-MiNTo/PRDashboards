import { SIZE_OPTIONS, type SizeBucket } from '@/lib/size';
import type { SizeCounts } from '@/lib/view';
import styles from './SizeTabs.module.css';

export interface SizeTabsProps {
  value: SizeBucket;
  onChange: (size: SizeBucket) => void;
  /** Pull requests each tab lists under the other switches of the view. */
  counts: SizeCounts;
}

/**
 * A segmented control that filters the list by lines changed. The buttons are toggles
 * (`aria-pressed`): the list is the same one, narrowed, so there are no panels to switch.
 */
export function SizeTabs({ value, onChange, counts }: SizeTabsProps) {
  return (
    <div className={styles.row} role="group" aria-label="Size">
      <span className={styles.eyebrow} aria-hidden="true">
        Size
      </span>
      <div className={styles.tabs}>
        {SIZE_OPTIONS.map((o) => (
          <button
            key={o.id}
            type="button"
            className={styles.tab}
            aria-pressed={value === o.id}
            title={o.hint}
            onClick={() => onChange(o.id)}
          >
            {o.label} <span className={styles.badge}>{counts[o.id]}</span>
          </button>
        ))}
      </div>
    </div>
  );
}
