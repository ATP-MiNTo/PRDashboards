import type { HistoryItem } from '@/api/client';
import { githubPrUrl } from './snapshot';
import { inShow, type Role, type ShowMode } from './show';
import { sizeOf, type SortChoice } from './sort';
import { bucketOf, inSize, type SizeBucket } from './size';
import type { SizeCounts } from './view';

/** What became of one Jira ticket of a merged pull request. */
export interface HistoryTicket {
  key: string;
  /** moved: it went to `status`. left: it stayed in `status`. failed: the move did not work. */
  kind: 'moved' | 'left' | 'failed';
  /** The Jira status after the merge, null when it is not known. */
  status: string | null;
  /** The pending retry of a failed move. */
  retryId: number | null;
}

export type HistorySource = 'dashboard' | 'github' | 'import';

/** One merged pull request, as the History view lists it. */
export interface HistoryRow {
  prId: string;
  title: string;
  repo: string;
  number: number;
  author: string | null;
  additions: number | null;
  deletions: number | null;
  roles: Role[];
  source: HistorySource;
  /** When it merged, in milliseconds. */
  at: number;
  tickets: HistoryTicket[];
}

const KINDS = ['moved', 'left', 'failed'] as const;
const SOURCES = ['dashboard', 'github', 'import'] as const;

/** The row model of a server item. An outcome or source the web does not know reads as "left" or "github". */
export function historyRow(item: HistoryItem): HistoryRow {
  return {
    prId: item.prId,
    title: item.title,
    repo: item.repo,
    number: item.number,
    author: item.author,
    additions: item.additions,
    deletions: item.deletions,
    roles: item.roles.filter(
      (r): r is Role => r === 'assigned' || r === 'authored' || r === 'reviewer',
    ),
    source: SOURCES.find((s) => s === item.source) ?? 'github',
    at: Date.parse(item.mergedAt),
    tickets: item.tickets.map((t) => ({
      key: t.key,
      kind: KINDS.find((k) => k === t.outcome) ?? 'left',
      status: t.status,
      retryId: t.retryId,
    })),
  };
}

/** The words of a ticket badge: "INP-104 moved to Done", "INP-105 left in In Review". */
export function ticketText(t: HistoryTicket): string {
  switch (t.kind) {
    case 'moved':
      return `${t.key} moved to ${t.status ?? 'its new status'}`;
    case 'failed':
      return `${t.key} did not move`;
    default:
      return t.status ? `${t.key} left in ${t.status}` : `${t.key} left as it was`;
  }
}

/** Whether a row answers the header search: every word is in the title, repository, number or a ticket key. */
export function matchesHistory(e: HistoryRow, terms: readonly string[]): boolean {
  if (terms.length === 0) return true;
  const text = [e.title, e.repo, String(e.number), ...e.tickets.map((t) => t.key)]
    .join('\n')
    .toLowerCase();
  return terms.every((t) => text.includes(t));
}

/** When it merged, in the words of the design: "just now", "5m ago", "2h ago", "Yesterday", "3d ago". */
export function mergedWhen(at: number, now: number): string {
  const min = Math.max(0, Math.floor((now - at) / 60_000));
  if (min < 1) return 'just now';
  if (min < 60) return `${min}m ago`;
  const hours = Math.floor(min / 60);
  if (hours < 24) return `${hours}h ago`;
  const days = Math.floor(hours / 24);
  return days === 1 ? 'Yesterday' : `${days}d ago`;
}

/** The pull request on GitHub, rebuilt from validated parts. */
export const historyUrl = (e: Pick<HistoryRow, 'repo' | 'number'>): string | null =>
  githubPrUrl(e.repo, e.number);

/** The Jira link of a ticket, rebuilt from the site address and a validated key. */
export function jiraTicketUrl(siteUrl: string | null | undefined, key: string): string | null {
  if (!siteUrl || !/^[A-Z][A-Z0-9]+-\d+$/.test(key)) return null;
  return `${siteUrl.replace(/\/+$/, '')}/browse/${key}`;
}

// ---------------------------------------------------------------------------------------------
// Date range

export type RangePreset = 'today' | '7d' | '30d' | '90d' | 'year' | '12m' | 'all' | 'custom';

export const RANGE_OPTIONS: readonly { id: RangePreset; label: string }[] = [
  { id: 'today', label: 'Today' },
  { id: '7d', label: '7 days' },
  { id: '30d', label: '30 days' },
  { id: '90d', label: '90 days' },
  { id: 'year', label: 'This year' },
  { id: '12m', label: 'Last 12 months' },
  { id: 'all', label: 'All time' },
  { id: 'custom', label: 'Custom' },
];

/** What the person chose: a preset, or two days (YYYY-MM-DD, both included) for Custom. */
export interface RangeChoice {
  preset: RangePreset;
  from: string;
  to: string;
}

export const DEFAULT_RANGE: RangeChoice = { preset: '30d', from: '', to: '' };

/** A range as the server takes it: Unix seconds, `from` included and `to` excluded. */
export interface DateRange {
  from: number;
  to: number;
  /** The first and last day it covers (YYYY-MM-DD, local), for file names. */
  fromDay: string;
  toDay: string;
}

/** The longest range the server answers. */
export const MAX_YEARS = 10;

const pad = (n: number) => String(n).padStart(2, '0');

/** YYYY-MM-DD of a date in the browser's time zone. */
export const dayString = (d: Date): string =>
  `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;

/** A YYYY-MM-DD day as local midnight, or null when it is not a real day. */
export function parseDay(day: string): Date | null {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(day);
  if (!m) return null;
  const [y, mo, d] = [Number(m[1]), Number(m[2]), Number(m[3])];
  const date = new Date(y, mo - 1, d);
  return date.getFullYear() === y && date.getMonth() === mo - 1 && date.getDate() === d
    ? date
    : null;
}

function between(start: Date, endExclusive: Date): DateRange {
  const last = new Date(
    endExclusive.getFullYear(),
    endExclusive.getMonth(),
    endExclusive.getDate() - 1,
  );
  return {
    from: Math.floor(start.getTime() / 1000),
    to: Math.floor(endExclusive.getTime() / 1000),
    fromDay: dayString(start),
    toDay: dayString(last),
  };
}

/**
 * The range of a choice in the browser's time zone, with the clock passed in. Presets end at the end
 * of today. A custom range is null while a day is missing, not a real day, in the wrong order, or
 * the range is longer than the server answers.
 */
export function rangeOf(choice: RangeChoice, now: Date): DateRange | null {
  const y = now.getFullYear();
  const m = now.getMonth();
  const d = now.getDate();
  const tomorrow = new Date(y, m, d + 1);
  switch (choice.preset) {
    case 'today':
      return between(new Date(y, m, d), tomorrow);
    case '7d':
      return between(new Date(y, m, d - 6), tomorrow);
    case '30d':
      return between(new Date(y, m, d - 29), tomorrow);
    case '90d':
      return between(new Date(y, m, d - 89), tomorrow);
    case 'year':
      return between(new Date(y, 0, 1), tomorrow);
    case '12m':
      return between(new Date(y - 1, m, d + 1), tomorrow);
    case 'all':
      return between(new Date(y - MAX_YEARS, m, d + 1), tomorrow);
    case 'custom': {
      const from = parseDay(choice.from);
      const to = parseDay(choice.to);
      if (!from || !to || to < from) return null;
      const end = new Date(to.getFullYear(), to.getMonth(), to.getDate() + 1);
      if (end > new Date(from.getFullYear() + MAX_YEARS, from.getMonth(), from.getDate()))
        return null;
      return between(from, end);
    }
  }
}

/** The presets the range picker lists: every option but Custom, which the calendar makes. */
export const PRESET_OPTIONS = RANGE_OPTIONS.filter((o) => o.id !== 'custom');

const MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];

/** A YYYY-MM-DD day as "28 Nov 2026", or the text itself when it is not a real day. */
export function shortDay(day: string): string {
  const d = parseDay(day);
  return d ? `${d.getDate()} ${MONTHS[d.getMonth()]} ${d.getFullYear()}` : day;
}

/** What the range button says: the preset's words, or "1 Nov 2026 \u2013 28 Nov 2026" for a custom range. */
export function rangeButtonLabel(choice: RangeChoice): string {
  if (choice.preset !== 'custom') {
    return RANGE_OPTIONS.find((o) => o.id === choice.preset)?.label ?? choice.preset;
  }
  if (!parseDay(choice.from) || !parseDay(choice.to)) return 'Custom';
  return `${shortDay(choice.from)} \u2013 ${shortDay(choice.to)}`;
}

const isPreset = (v: unknown): v is RangePreset => RANGE_OPTIONS.some((o) => o.id === v);

/** The stored choice, or the default for anything else. */
export function parseRange(raw: string | null): RangeChoice {
  if (raw === null) return DEFAULT_RANGE;
  try {
    const v = JSON.parse(raw) as Partial<RangeChoice> | null;
    if (!v || !isPreset(v.preset)) return DEFAULT_RANGE;
    return {
      preset: v.preset,
      from: typeof v.from === 'string' ? v.from : '',
      to: typeof v.to === 'string' ? v.to : '',
    };
  } catch {
    return DEFAULT_RANGE;
  }
}

export const RANGE_KEY = 'prd-history-range';

// ---------------------------------------------------------------------------------------------
// Filters and summary

/** Rows that stay for the size step, the Show switch and the header search. */
export function filterRows(
  rows: readonly HistoryRow[],
  view: { size: SizeBucket; show: ShowMode; terms: readonly string[] },
): HistoryRow[] {
  return rows.filter(
    (r) => inSize(r, view.size) && inShow(r, view.show) && matchesHistory(r, view.terms),
  );
}

/** How many rows each size step lists under the Show switch and the search. */
export function historySizeCounts(
  rows: readonly HistoryRow[],
  view: { show: ShowMode; terms: readonly string[] },
): SizeCounts {
  const out: SizeCounts = { all: 0, xs: 0, s: 0, m: 0, l: 0 };
  for (const r of rows) {
    if (!inShow(r, view.show) || !matchesHistory(r, view.terms)) continue;
    out.all += 1;
    const b = bucketOf(r);
    if (b) out[b] += 1;
  }
  return out;
}

export interface HistorySummary {
  total: number;
  /** Pull requests the user was asked to review (the reviewer role). */
  requested: number;
  /** Pull requests assigned to the user or opened by the user. */
  mine: number;
  /** Distinct ticket keys. */
  tickets: number;
  /** Pull requests with at least one failed ticket move. */
  failed: number;
}

const isMine = (r: HistoryRow) => r.roles.includes('assigned') || r.roles.includes('authored');

export function summary(rows: readonly HistoryRow[]): HistorySummary {
  const keys = new Set<string>();
  let requested = 0;
  let mine = 0;
  let failed = 0;
  for (const r of rows) {
    if (r.roles.includes('reviewer')) requested += 1;
    if (isMine(r)) mine += 1;
    if (r.tickets.some((t) => t.kind === 'failed')) failed += 1;
    for (const t of r.tickets) keys.add(t.key);
  }
  return { total: rows.length, requested, mine, tickets: keys.size, failed };
}

// ---------------------------------------------------------------------------------------------
// Sort

export type HistorySortKey = 'merged' | 'title' | 'repo' | 'size';

export const HISTORY_SORT_OPTIONS: readonly SortChoice<HistorySortKey>[] = [
  { value: 'merged', label: 'Recently merged', hint: 'newest merge first' },
  { value: 'title', label: 'Title', hint: 'A to Z' },
  { value: 'repo', label: 'Repository', hint: 'by repository, then PR number' },
  { value: 'size', label: 'Size of change', hint: 'most lines changed first' },
];

export const DEFAULT_HISTORY_SORT: HistorySortKey = 'merged';

const text = (a: string, b: string) =>
  a.localeCompare(b, undefined, { sensitivity: 'base', numeric: true });

/** Compares in the option's natural order: negative when `a` comes first. */
function compareRows(key: HistorySortKey, a: HistoryRow, b: HistoryRow): number {
  switch (key) {
    case 'merged':
      return b.at - a.at;
    case 'title':
      return text(a.title, b.title);
    case 'repo':
      return text(a.repo, b.repo) || a.number - b.number;
    case 'size':
      return sizeOf(b) - sizeOf(a);
  }
}

/**
 * The rows in the order of a key. Equal keys keep the incoming order; `reversed` flips the natural
 * direction (the incoming order of ties stays). A new array; the input is not changed.
 */
export function sortRows(
  rows: readonly HistoryRow[],
  key: HistorySortKey,
  reversed: boolean,
): HistoryRow[] {
  const sign = reversed ? -1 : 1;
  return rows
    .map((r, i) => ({ r, i }))
    .sort((x, y) => sign * compareRows(key, x.r, y.r) || x.i - y.i)
    .map((e) => e.r);
}

/** The tiles of the summary strip. Each one filters the list to its rows ("total" lifts the filter). */
export type Tile = 'total' | 'requested' | 'mine' | 'tickets' | 'failed';

export function applyTile(rows: readonly HistoryRow[], tile: Tile): HistoryRow[] {
  switch (tile) {
    case 'requested':
      return rows.filter((r) => r.roles.includes('reviewer'));
    case 'mine':
      return rows.filter(isMine);
    case 'tickets':
      return rows.filter((r) => r.tickets.length > 0);
    case 'failed':
      return rows.filter((r) => r.tickets.some((t) => t.kind === 'failed'));
    default:
      return [...rows];
  }
}

// ---------------------------------------------------------------------------------------------
// CSV

/**
 * One CSV cell (RFC 4180). A cell that starts with = + - @ tab or CR would be read as a formula by a
 * spreadsheet, so a single quote goes in front of it. A cell with a comma, a quote or a line break is
 * quoted, and its quotes are doubled.
 */
export function csvCell(value: string): string {
  const safe = /^[=+\-@\t\r]/.test(value) ? `'${value}` : value;
  return /[",\r\n]/.test(safe) ? `"${safe.replaceAll('"', '""')}"` : safe;
}

/** The byte order mark that lets Excel read the file as UTF-8. It starts the file, not a cell. */
export const CSV_BOM = '\uFEFF';

/** A file starts with the byte order mark. Rows end with CRLF, the last one too. */
export const csv = (lines: readonly (readonly string[])[]): string =>
  CSV_BOM + lines.map((cells) => cells.map(csvCell).join(',')).join('\r\n') + '\r\n';

/** A moment as ISO 8601 in the browser's time zone, with its offset: 2026-11-24T13:00:00+01:00. */
export function localIso(ms: number): string {
  const d = new Date(ms);
  const off = -d.getTimezoneOffset();
  const sign = off < 0 ? '-' : '+';
  const abs = Math.abs(off);
  return (
    `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}` +
    `T${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}` +
    `${sign}${pad(Math.floor(abs / 60))}:${pad(abs % 60)}`
  );
}

const ROLE_WORDS: Record<Role, string> = {
  assigned: 'Assigned',
  authored: 'Opened by me',
  reviewer: 'Review requested',
};

const num = (n: number | null) => (n === null ? '' : String(n));

/** The pull requests CSV: one row per pull request, in the order given. */
export function prsCsv(rows: readonly HistoryRow[]): string {
  return csv([
    [
      'Merged at',
      'Repository',
      'Number',
      'Title',
      'Author',
      'Lines added',
      'Lines removed',
      'Role',
      'Tickets',
      'Source',
      'URL',
    ],
    ...rows.map((r) => [
      localIso(r.at),
      r.repo,
      String(r.number),
      r.title,
      r.author ?? '',
      num(r.additions),
      num(r.deletions),
      r.roles.map((x) => ROLE_WORDS[x]).join(' + '),
      r.tickets.map((t) => t.key).join('; '),
      r.source,
      historyUrl(r) ?? '',
    ]),
  ]);
}

/**
 * The tickets CSV: one row per ticket, even when it is in several pull requests. Status and Outcome
 * are those of its latest merge. Newest tickets first.
 */
export function ticketsCsv(rows: readonly HistoryRow[]): string {
  interface Acc {
    key: string;
    last: HistoryRow;
    ticket: HistoryTicket;
    prs: HistoryRow[];
  }
  const byKey = new Map<string, Acc>();
  for (const r of rows) {
    for (const t of r.tickets) {
      const acc = byKey.get(t.key);
      if (!acc) {
        byKey.set(t.key, { key: t.key, last: r, ticket: t, prs: [r] });
        continue;
      }
      acc.prs.push(r);
      if (r.at > acc.last.at) Object.assign(acc, { last: r, ticket: t });
    }
  }
  const list = [...byKey.values()].sort(
    (a, b) => b.last.at - a.last.at || a.key.localeCompare(b.key),
  );
  return csv([
    ['Ticket', 'Status', 'Outcome', 'Pull requests', 'Last merged at'],
    ...list.map((a) => [
      a.key,
      a.ticket.status ?? '',
      a.ticket.kind,
      [...a.prs]
        .sort((x, y) => y.at - x.at)
        .map((p) => `${p.repo}#${p.number}`)
        .join('; '),
      localIso(a.last.at),
    ]),
  ]);
}

/** The file name of an export: prdash-prs-2026-11-01-to-2026-11-28.csv. */
export const csvName = (kind: 'prs' | 'tickets', range: Pick<DateRange, 'fromDay' | 'toDay'>) =>
  `prdash-${kind}-${range.fromDay}-to-${range.toDay}.csv`;
