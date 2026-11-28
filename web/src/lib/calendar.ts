import { MAX_YEARS, dayString, parseDay } from './history';

/** The month names of the calendar heading and of a day's accessible name. */
export const MONTH_NAMES = [
  'January',
  'February',
  'March',
  'April',
  'May',
  'June',
  'July',
  'August',
  'September',
  'October',
  'November',
  'December',
] as const;

/** The weeks start on Monday. */
export const WEEKDAYS = ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'] as const;

/** A month of the calendar: `month` counts from 0 (January). */
export interface MonthRef {
  year: number;
  month: number;
}

export interface CalendarDay {
  /** YYYY-MM-DD. */
  day: string;
  /** The day of the month, 1 to 31. */
  date: number;
  /** False for the days of the neighbouring months that fill the first and last week. */
  inMonth: boolean;
}

const at = (y: number, m: number, d: number) => new Date(y, m, d);

/** The month a YYYY-MM-DD day is in, or null when it is not a real day. */
export function monthOf(day: string): MonthRef | null {
  const d = parseDay(day);
  return d ? { year: d.getFullYear(), month: d.getMonth() } : null;
}

/** The month `delta` months from `ref` (negative goes back). */
export function addMonths(ref: MonthRef, delta: number): MonthRef {
  const d = at(ref.year, ref.month + delta, 1);
  return { year: d.getFullYear(), month: d.getMonth() };
}

/** "November 2026". */
export const monthLabel = (ref: MonthRef): string => `${MONTH_NAMES[ref.month]} ${ref.year}`;

/** "28 November 2026", the accessible name of a day button. */
export function dayLabel(day: string): string {
  const d = parseDay(day);
  return d ? `${d.getDate()} ${MONTH_NAMES[d.getMonth()]} ${d.getFullYear()}` : day;
}

/** The month as six weeks of seven days, Monday first, so the grid never changes height. */
export function monthGrid(ref: MonthRef): CalendarDay[][] {
  const first = at(ref.year, ref.month, 1);
  const lead = (first.getDay() + 6) % 7;
  const weeks: CalendarDay[][] = [];
  for (let w = 0; w < 6; w++) {
    const week: CalendarDay[] = [];
    for (let i = 0; i < 7; i++) {
      const d = at(ref.year, ref.month, 1 - lead + w * 7 + i);
      week.push({
        day: dayString(d),
        date: d.getDate(),
        inMonth: d.getMonth() === ref.month,
      });
    }
    weeks.push(week);
  }
  return weeks;
}

/** The day `delta` days from `day`; the day itself when `day` is not a real day. */
export function addDays(day: string, delta: number): string {
  const d = parseDay(day);
  return d ? dayString(at(d.getFullYear(), d.getMonth(), d.getDate() + delta)) : day;
}

/** The same day of the month `delta` months on, or the last day of that month when it is shorter. */
export function addMonthsToDay(day: string, delta: number): string {
  const d = parseDay(day);
  if (!d) return day;
  const target = addMonths({ year: d.getFullYear(), month: d.getMonth() }, delta);
  const last = at(target.year, target.month + 1, 0).getDate();
  return dayString(at(target.year, target.month, Math.min(d.getDate(), last)));
}

/** The first and the last day in order. YYYY-MM-DD strings compare as days do. */
export function orderDays(a: string, b: string): [string, string] {
  return a <= b ? [a, b] : [b, a];
}

/** Whether two days, in any order, are a range the server answers: at most ten years. */
export function spanAllowed(a: string, b: string): boolean {
  const [from, to] = orderDays(a, b);
  const f = parseDay(from);
  const t = parseDay(to);
  if (!f || !t) return false;
  const end = at(t.getFullYear(), t.getMonth(), t.getDate() + 1);
  return end <= at(f.getFullYear() + MAX_YEARS, f.getMonth(), f.getDate());
}

/**
 * Whether a day cannot be chosen: it is after `today` (the clock is passed in), or, once a first
 * day is chosen, it would make a range longer than ten years.
 */
export function dayDisabled(day: string, today: string, anchor: string | null): boolean {
  if (day > today) return true;
  return anchor !== null && !spanAllowed(anchor, day);
}

/** The result of a click on a day. */
export interface Pick {
  /** The first day waiting for the second click, or null when the pick is complete or not begun. */
  anchor: string | null;
  /** The finished range, with the days in order, or null while the second day is awaited. */
  range: { from: string; to: string } | null;
}

/**
 * One click of the two-click flow: the first click sets the start, the second sets the end (the two
 * swap when the second is earlier). A disabled day changes nothing.
 */
export function pickDay(anchor: string | null, day: string, today: string): Pick {
  if (dayDisabled(day, today, anchor)) return { anchor, range: null };
  if (anchor === null) return { anchor: day, range: null };
  const [from, to] = orderDays(anchor, day);
  return { anchor: null, range: { from, to } };
}

/** Whether `day` is in the span from `a` to `b`, in any order, both included. */
export function inSpan(day: string, a: string, b: string): boolean {
  const [from, to] = orderDays(a, b);
  return day >= from && day <= to;
}
