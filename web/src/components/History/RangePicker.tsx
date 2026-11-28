'use client';

import {
  memo,
  useCallback,
  useEffect,
  useId,
  useRef,
  useState,
  type KeyboardEvent,
  type MouseEvent,
} from 'react';
import { createPortal } from 'react-dom';
import {
  WEEKDAYS,
  addDays,
  addMonths,
  addMonthsToDay,
  dayDisabled,
  dayLabel,
  inSpan,
  monthGrid,
  monthLabel,
  monthOf,
  orderDays,
  pickDay,
  type MonthRef,
} from '@/lib/calendar';
import { PRESET_OPTIONS, parseDay, rangeButtonLabel, type RangeChoice } from '@/lib/history';
import { FOCUSABLE } from '@/lib/focus';
import { usePopover } from '../Dropdown/usePopover';
import styles from './RangePicker.module.css';

interface DayProps {
  day: string;
  date: number;
  inMonth: boolean;
  disabled: boolean;
  today: boolean;
  tabbable: boolean;
  /** The first or the last day of the range, or the first day while the second is awaited. */
  edge: boolean;
  /** Between the edges, or in the preview of the span to the day the pointer is on. */
  between: boolean;
  /** Part of the range that is applied now (for assistive technology). */
  selected: boolean;
}

/** One day of the grid. A grid cell holding a button; the grid reads clicks and hovers by `data-day`. */
const Day = memo(function Day(p: DayProps) {
  const cls = [styles.day];
  if (!p.inMonth) cls.push(styles.outside);
  if (p.today) cls.push(styles.today);
  if (p.between) cls.push(styles.between);
  if (p.edge) cls.push(styles.edge);
  return (
    <td role="gridcell" aria-selected={p.selected} className={styles.cell}>
      <button
        type="button"
        className={cls.join(' ')}
        data-day={p.day}
        aria-label={dayLabel(p.day)}
        aria-disabled={p.disabled || undefined}
        aria-current={p.today ? 'date' : undefined}
        tabIndex={p.tabbable ? 0 : -1}
      >
        {p.date}
      </button>
    </td>
  );
});

interface CalendarProps {
  choice: RangeChoice;
  /** Today, YYYY-MM-DD; days after it cannot be chosen. */
  today: string;
  onRange: (from: string, to: string) => void;
}

/** The month grid with the two-click flow. Starts at the month of the custom range, else today's. */
function Calendar({ choice, today, onRange }: CalendarProps) {
  const headingId = useId();
  const applied =
    choice.preset === 'custom' && parseDay(choice.from) && parseDay(choice.to)
      ? orderDays(choice.from, choice.to)
      : null;
  const start = applied ? applied[0] : today;
  const [view, setView] = useState<MonthRef>(() => monthOf(start) ?? { year: 1970, month: 0 });
  const [cursor, setCursor] = useState(start);
  const [anchor, setAnchor] = useState<string | null>(null);
  const [hover, setHover] = useState<string | null>(null);
  const moved = useRef(false);
  const grid = useRef<HTMLTableElement>(null);

  // Keys move the focus to the day the cursor is on once it is drawn (it may be in another month).
  useEffect(() => {
    if (!moved.current) return;
    moved.current = false;
    grid.current?.querySelector<HTMLElement>(`[data-day="${cursor}"]`)?.focus();
  }, [cursor, view]);

  const weeks = monthGrid(view);
  const atToday = monthOf(today);
  const lastMonth = atToday !== null && atToday.year === view.year && atToday.month === view.month;

  const goTo = (day: string) => {
    const next = day > today ? today : day;
    moved.current = true;
    setCursor(next);
    setView(monthOf(next) ?? view);
  };

  const step = (delta: number) => {
    const next = addMonths(view, delta);
    const day = addMonthsToDay(cursor, delta);
    setView(next);
    setCursor(day > today ? today : day);
  };

  const choose = (day: string) => {
    const result = pickDay(anchor, day, today);
    setCursor(day);
    if (result.range) onRange(result.range.from, result.range.to);
    else setAnchor(result.anchor);
  };

  const onClick = (e: MouseEvent<HTMLElement>) => {
    const day = (e.target as HTMLElement).closest<HTMLElement>('[data-day]')?.dataset.day;
    if (day) choose(day);
  };

  const onHover = (e: { target: EventTarget }) => {
    const day = (e.target as HTMLElement).closest<HTMLElement>('[data-day]')?.dataset.day;
    if (day) setHover(day);
  };

  const onKeyDown = (e: KeyboardEvent<HTMLElement>) => {
    const day = (e.target as HTMLElement).dataset?.day;
    if (!day) return;
    const delta: Record<string, string> = {
      ArrowLeft: addDays(day, -1),
      ArrowRight: addDays(day, 1),
      ArrowUp: addDays(day, -7),
      ArrowDown: addDays(day, 7),
      PageUp: addMonthsToDay(day, -1),
      PageDown: addMonthsToDay(day, 1),
    };
    const next = delta[e.key];
    if (next === undefined) return;
    e.preventDefault();
    goTo(next);
  };

  // The preview runs from the first day to the day the pointer or the focus is on.
  const previewEnd =
    anchor !== null && hover !== null && !dayDisabled(hover, today, anchor) ? hover : anchor;

  return (
    <div className={styles.calendar}>
      <div className={styles.monthBar}>
        <button
          type="button"
          className={styles.nav}
          aria-label="Previous month"
          onClick={() => step(-1)}
        >
          {'‹'}
        </button>
        <h3 id={headingId} className={styles.month} aria-live="polite">
          {monthLabel(view)}
        </h3>
        <button
          type="button"
          className={styles.nav}
          aria-label="Next month"
          disabled={lastMonth}
          onClick={() => step(1)}
        >
          {'›'}
        </button>
      </div>
      <table
        ref={grid}
        role="grid"
        className={styles.grid}
        aria-labelledby={headingId}
        onPointerLeave={() => setHover(null)}
      >
        <thead>
          <tr role="row">
            {WEEKDAYS.map((w) => (
              <th key={w} role="columnheader" scope="col" className={styles.weekday}>
                {w}
              </th>
            ))}
          </tr>
        </thead>
        <tbody onClick={onClick} onPointerOver={onHover} onFocus={onHover} onKeyDown={onKeyDown}>
          {weeks.map((week) => (
            <tr key={week[0]?.day} role="row">
              {week.map((d) => {
                const picking = anchor !== null;
                const edge = picking
                  ? d.day === anchor || (previewEnd !== null && d.day === previewEnd)
                  : applied !== null && (d.day === applied[0] || d.day === applied[1]);
                const between = picking
                  ? previewEnd !== null && inSpan(d.day, anchor, previewEnd)
                  : applied !== null && inSpan(d.day, applied[0], applied[1]);
                return (
                  <Day
                    key={d.day}
                    day={d.day}
                    date={d.date}
                    inMonth={d.inMonth}
                    disabled={dayDisabled(d.day, today, anchor)}
                    today={d.day === today}
                    tabbable={d.day === cursor}
                    edge={edge}
                    between={between}
                    selected={picking ? d.day === anchor : between}
                  />
                );
              })}
            </tr>
          ))}
        </tbody>
      </table>
      <p className={styles.help} role="status">
        {anchor === null
          ? 'Choose the first day.'
          : `From ${dayLabel(anchor)}. Choose the last day.`}
      </p>
    </div>
  );
}

export interface RangePickerProps {
  choice: RangeChoice;
  /** Today in the browser's time zone, YYYY-MM-DD (the clock is the caller's). */
  today: string;
  onChange: (choice: RangeChoice) => void;
}

/**
 * The range control of the History view: one button with the current range that opens a popover
 * with the ready-made ranges and a month calendar. In the calendar the first click is the first day
 * and the second the last (swapped when it is earlier); that applies a custom range and closes the
 * popover. Escape closes it and keeps the range, giving the focus back to the button.
 */
export function RangePicker({ choice, today, onChange }: RangePickerProps) {
  const id = useId();
  const button = useRef<HTMLButtonElement>(null);
  const [open, setOpen] = useState(false);
  const { pop, place } = usePopover(open, button, setOpen, {
    side: 'auto',
    gap: 4,
    matchWidth: false,
  });

  const close = useCallback((back = true) => {
    setOpen(false);
    if (back) button.current?.focus();
  }, []);

  useEffect(() => {
    if (open) pop.current?.focus();
  }, [open, pop]);

  // A press anywhere else closes it and leaves the focus where the press put it.
  useEffect(() => {
    if (!open) return;
    const away = (e: Event) => {
      const at = e.target;
      if (!(at instanceof Node)) return;
      if (button.current?.contains(at) || pop.current?.contains(at)) return;
      close(false);
    };
    document.addEventListener('mousedown', away);
    return () => document.removeEventListener('mousedown', away);
  }, [open, close, pop]);

  const onKeyDown = (e: KeyboardEvent) => {
    if (e.key === 'Escape') {
      e.preventDefault();
      e.stopPropagation();
      close();
      return;
    }
    if (e.key !== 'Tab') return;
    // Leaving the popover by Tab: carry on from the button, which is where it was opened.
    const items = [...(pop.current?.querySelectorAll<HTMLElement>(FOCUSABLE) ?? [])].filter(
      (el) => el.tabIndex >= 0,
    );
    const active = document.activeElement;
    const leaving = e.shiftKey
      ? active === items[0] || active === pop.current
      : active === items[items.length - 1];
    if (leaving) close();
  };

  return (
    <>
      <button
        ref={button}
        type="button"
        className={styles.button}
        aria-label={`Range, ${rangeButtonLabel(choice)}`}
        aria-haspopup="dialog"
        aria-expanded={open}
        aria-controls={open ? id : undefined}
        onClick={() => (open ? close() : setOpen(true))}
      >
        <span>{rangeButtonLabel(choice)}</span>
        <span className={styles.caret} aria-hidden="true" />
      </button>
      {open &&
        createPortal(
          <div
            ref={place}
            id={id}
            role="dialog"
            aria-label="Choose a range"
            tabIndex={-1}
            className={styles.popover}
            onKeyDown={onKeyDown}
          >
            <div className={styles.presets} role="group" aria-label="Ready-made ranges">
              {PRESET_OPTIONS.map((o) => (
                <button
                  key={o.id}
                  type="button"
                  className={styles.preset}
                  aria-pressed={choice.preset === o.id}
                  onClick={() => {
                    onChange({ ...choice, preset: o.id });
                    close();
                  }}
                >
                  {o.label}
                </button>
              ))}
            </div>
            <Calendar
              choice={choice}
              today={today}
              onRange={(from, to) => {
                onChange({ preset: 'custom', from, to });
                close();
              }}
            />
          </div>,
          document.body,
        )}
    </>
  );
}
