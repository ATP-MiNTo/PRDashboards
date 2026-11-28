import { useEffect, useRef, useState } from 'react';
import { reducedMotion } from '@/lib/storage';
import styles from './Toolbar.module.css';

/** The colour of the dot an option shows before its label, the same green and red as the cards. */
export type RollTone = 'green' | 'red';

export interface RollOption<T extends string> {
  id: T;
  label: string;
  /** A dot of this colour before the label. Without it there is no dot. */
  tone?: RollTone;
}

/**
 * An option that means "use the default" instead of a value. With it the switch has two states: the
 * default, or an explicit value.
 */
export interface DefaultChoice<T extends string> {
  /** The id of the option that means "use the default". */
  id: T;
  /** The explicit option the default resolves to now: a click from the default goes to the one after it. */
  resolvesTo?: T;
  /** The explicit option to go back to when the default is switched off. Without it, `resolvesTo`. */
  remembered?: T;
}

/** What the tooltip and the accessible name say about the two states of a switch with a default. */
export const ROLL_DEFAULT_HINT =
  'Click: next choice. Right-click, Shift+click or Shift+Enter: use default or choose';

/** What the tooltip and the accessible name say about a switch that has a reset option. */
export const ROLL_RESET_HINT = 'Click: next choice. Right-click, Escape or Backspace: reset';

export interface RollSwitchProps<T extends string> {
  /** What the switch controls, for the accessible name and the announcement. */
  name: string;
  options: readonly RollOption<T>[];
  value: T;
  onChange: (next: T) => void;
  /** The number of items the current state shows, as a badge. Without it there is no badge. */
  count?: number;
  /** "field": the roll of a dialog, as wide as its column with the label 12px in. */
  variant?: 'toolbar' | 'field';
  /**
   * Makes one option the "use the default" state. A click then turns through the other options only,
   * and a right-click, the Menu key, Shift+click or Shift+Enter (a keyboard "click" carries the Shift
   * state) switches the default on or off. Without it every click turns through all the options.
   */
  defaultChoice?: DefaultChoice<T>;
  /**
   * The option a right-click, Escape, Backspace or Delete goes straight back to, from any step. A
   * click still turns through every option. Not with `defaultChoice`, which has its own right-click.
   */
  resetTo?: T;
}

export const ROLL_MS = 300;

/** A button that cycles through its options; the label rolls upward as it changes. */
export function RollSwitch<T extends string>({
  name,
  options,
  value,
  onChange,
  count,
  variant = 'toolbar',
  defaultChoice,
  resetTo,
}: RollSwitchProps<T>) {
  const current = options.find((o) => o.id === value) ?? options[0];
  const [from, setFrom] = useState<RollOption<T> | null>(null);
  const [announce, setAnnounce] = useState('');
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  useEffect(() => () => clearTimeout(timer.current), []);
  if (!current) return null;

  const go = (next: RollOption<T> | undefined) => {
    if (!next) return;
    if (!reducedMotion()) {
      setFrom(current);
      clearTimeout(timer.current);
      timer.current = setTimeout(() => setFrom(null), ROLL_MS);
    }
    setAnnounce(`${name}: ${next.label}`);
    onChange(next.id);
  };

  const line = (o: RollOption<T>) => (
    <span className={styles.rollLine}>
      {o.tone && <span className={`${styles.rollDot} ${styles[`rollDot_${o.tone}`]}`} />}
      {o.label}
    </span>
  );

  // A switch with a default has nothing to roll to when the turn has one option only.
  const goIfOther = (next: RollOption<T> | undefined) => {
    if (next && next.id !== current.id) go(next);
  };

  const dc = defaultChoice;
  const explicit = options.filter((o) => o.id !== dc?.id);
  const inDefault = dc !== undefined && current.id === dc.id;

  // Without a default every option is in the turn. With one, the turn has the explicit options
  // only, and from the default it starts after the option the default resolves to.
  const click = () => {
    if (!dc) return go(options[(options.indexOf(current) + 1) % options.length]);
    const base = inDefault ? dc.resolvesTo : current.id;
    const i = explicit.findIndex((o) => o.id === base);
    goIfOther(explicit[(i + 1) % explicit.length]);
  };

  // The default is switched on, or off again to the value that was remembered.
  const toggleDefault = () => {
    if (!dc) return;
    if (!inDefault) return goIfOther(options.find((o) => o.id === dc.id));
    goIfOther(
      explicit.find((o) => o.id === dc.remembered) ??
        explicit.find((o) => o.id === dc.resolvesTo) ??
        explicit[0],
    );
  };

  const reset = () => goIfOther(options.find((o) => o.id === resetTo));
  const hint = dc ? ROLL_DEFAULT_HINT : resetTo === undefined ? undefined : ROLL_RESET_HINT;

  return (
    <>
      <button
        type="button"
        className={variant === 'field' ? `${styles.roll} ${styles.rollField}` : styles.roll}
        aria-label={`${name}, now ${current.label}${count === undefined ? '' : `, ${count}`}. ${hint ? `${hint}.` : 'Activate to switch.'}`}
        title={hint}
        onClick={(e) => (dc && e.shiftKey ? toggleDefault() : click())}
        onContextMenu={
          dc || resetTo !== undefined
            ? (e) => {
                e.preventDefault();
                if (dc) toggleDefault();
                else reset();
              }
            : undefined
        }
        onKeyDown={
          resetTo === undefined
            ? undefined
            : (e) => {
                if (e.key !== 'Escape' && e.key !== 'Backspace' && e.key !== 'Delete') return;
                // Already there: leave the key to whatever else listens for it.
                if (current.id === resetTo) return;
                e.preventDefault();
                reset();
              }
        }
      >
        <span className={styles.rollWin} aria-hidden="true">
          {/* While it rolls, the old label sits above the new one and both slide up together. */}
          <span
            key={`${value}${from?.id ?? ''}`}
            className={from === null ? undefined : styles.rollGo}
          >
            {from !== null && line(from)}
            {line(current)}
          </span>
        </span>
        {count !== undefined && (
          <span className={styles.badge} aria-hidden="true">
            {count}
          </span>
        )}
      </button>
      <span role="status" className={styles.sr}>
        {announce}
      </span>
    </>
  );
}
