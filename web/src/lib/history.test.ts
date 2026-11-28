import { describe, expect, it } from 'vitest';
import type { HistoryItem } from '@/api/client';
import type { SizeBucket } from './size';
import {
  DEFAULT_RANGE,
  applyTile,
  csv,
  csvCell,
  csvName,
  filterRows,
  historyRow,
  historySizeCounts,
  historyUrl,
  jiraTicketUrl,
  localIso,
  matchesHistory,
  rangeButtonLabel,
  shortDay,
  sortRows,
  HISTORY_SORT_OPTIONS,
  mergedWhen,
  parseDay,
  parseRange,
  prsCsv,
  rangeOf,
  summary,
  ticketText,
  ticketsCsv,
  type HistoryRow,
  type RangeChoice,
} from './history';

function item(over: Partial<HistoryItem> = {}): HistoryItem {
  return {
    prId: 'PR_1',
    repo: 'acme/web',
    number: 7,
    title: 'Fix login',
    author: 'ana',
    mergedAt: '2026-11-24T10:00:00Z',
    additions: 10,
    deletions: 2,
    roles: ['authored'],
    source: 'dashboard',
    tickets: [{ key: 'INP-1', status: 'Done', outcome: 'moved', retryId: null }],
    ...over,
  };
}

function row(over: Partial<HistoryRow> = {}): HistoryRow {
  return { ...historyRow(item()), ...over };
}

describe('historyRow', () => {
  it('maps an item', () => {
    expect(historyRow(item())).toEqual({
      prId: 'PR_1',
      title: 'Fix login',
      repo: 'acme/web',
      number: 7,
      author: 'ana',
      additions: 10,
      deletions: 2,
      roles: ['authored'],
      source: 'dashboard',
      at: Date.parse('2026-11-24T10:00:00Z'),
      tickets: [{ key: 'INP-1', kind: 'moved', status: 'Done', retryId: null }],
    });
  });

  it('reads an outcome, source or role it does not know as the quiet one', () => {
    const r = historyRow(
      item({
        source: 'else',
        roles: ['authored', 'reviewer', 'x'],
        tickets: [{ key: 'A-1', status: null, outcome: 'weird', retryId: null }],
      }),
    );
    expect(r.source).toBe('github');
    expect(r.roles).toEqual(['authored', 'reviewer']);
    expect(r.tickets[0]?.kind).toBe('left');
  });
});

describe('ticketText', () => {
  it('says what became of a ticket', () => {
    const t = (kind: 'moved' | 'left' | 'failed', status: string | null) =>
      ticketText({ key: 'INP-1', kind, status, retryId: null });
    expect(t('moved', 'Done')).toBe('INP-1 moved to Done');
    expect(t('left', 'In Review')).toBe('INP-1 left in In Review');
    expect(t('left', null)).toBe('INP-1 left as it was');
    expect(t('failed', null)).toBe('INP-1 did not move');
  });
});

describe('matchesHistory', () => {
  const r = row({ title: 'Add Login', number: 42 });
  it.each([
    [[], true],
    [['login'], true],
    [['acme/web', '42'], true],
    [['inp-1'], true],
    [['login', 'nope'], false],
  ])('%j -> %s', (terms, want) => expect(matchesHistory(r, terms)).toBe(want));
});

describe('mergedWhen', () => {
  const now = Date.parse('2026-11-24T12:00:00Z');
  it.each([
    [0, 'just now'],
    [59_000, 'just now'],
    [60_000, '1m ago'],
    [59 * 60_000, '59m ago'],
    [60 * 60_000, '1h ago'],
    [23 * 3_600_000, '23h ago'],
    [24 * 3_600_000, 'Yesterday'],
    [49 * 3_600_000, '2d ago'],
    [-5000, 'just now'],
  ])('%d ms ago -> %s', (d, want) => expect(mergedWhen(now - d, now)).toBe(want));
});

describe('links', () => {
  it('rebuilds the pull request link from validated parts', () => {
    expect(historyUrl({ repo: 'acme/web', number: 7 })).toBe('https://github.com/acme/web/pull/7');
    expect(historyUrl({ repo: 'acme', number: 7 })).toBeNull();
    expect(historyUrl({ repo: 'acme/web', number: 0 })).toBeNull();
  });
  it('rebuilds the Jira link from the site and a valid key', () => {
    expect(jiraTicketUrl('https://acme.atlassian.net/', 'INP-1')).toBe(
      'https://acme.atlassian.net/browse/INP-1',
    );
    expect(jiraTicketUrl('https://acme.atlassian.net', 'inp-1')).toBeNull();
    expect(jiraTicketUrl('https://acme.atlassian.net', 'A-1/../x')).toBeNull();
    expect(jiraTicketUrl(undefined, 'INP-1')).toBeNull();
  });
});

describe('date ranges', () => {
  // The clock is passed in, and every day is the browser's local day.
  const now = new Date(2026, 10, 24, 15, 30); // 24 November 2026, 15:30 local
  const day = (y: number, m: number, d: number) =>
    Math.floor(new Date(y, m - 1, d).getTime() / 1000);
  const choice = (preset: RangeChoice['preset'], from = '', to = ''): RangeChoice => ({
    preset,
    from,
    to,
  });

  it.each([
    ['today', day(2026, 11, 24), day(2026, 11, 25), '2026-11-24', '2026-11-24'],
    ['7d', day(2026, 11, 18), day(2026, 11, 25), '2026-11-18', '2026-11-24'],
    ['30d', day(2026, 10, 26), day(2026, 11, 25), '2026-10-26', '2026-11-24'],
    ['90d', day(2026, 8, 27), day(2026, 11, 25), '2026-08-27', '2026-11-24'],
    ['year', day(2026, 1, 1), day(2026, 11, 25), '2026-01-01', '2026-11-24'],
    ['12m', day(2025, 11, 25), day(2026, 11, 25), '2025-11-25', '2026-11-24'],
    ['all', day(2016, 11, 25), day(2026, 11, 25), '2016-11-25', '2026-11-24'],
  ] as const)('%s', (preset, from, to, fromDay, toDay) => {
    expect(rangeOf(choice(preset), now)).toEqual({ from, to, fromDay, toDay });
  });

  it('crosses a month and a year boundary', () => {
    const jan = new Date(2027, 0, 2, 9);
    expect(rangeOf(choice('7d'), jan)).toMatchObject({
      fromDay: '2026-12-27',
      toDay: '2027-01-02',
    });
    expect(rangeOf(choice('year'), jan)).toMatchObject({ fromDay: '2027-01-01' });
  });

  it('a custom range includes its last day', () => {
    expect(rangeOf(choice('custom', '2026-11-01', '2026-11-03'), now)).toEqual({
      from: day(2026, 11, 1),
      to: day(2026, 11, 4),
      fromDay: '2026-11-01',
      toDay: '2026-11-03',
    });
    expect(rangeOf(choice('custom', '2026-11-03', '2026-11-03'), now)?.to).toBe(day(2026, 11, 4));
  });

  it.each([
    ['', ''],
    ['2026-11-01', ''],
    ['2026-11-04', '2026-11-03'],
    ['2026-02-30', '2026-03-01'],
    ['yesterday', '2026-03-01'],
    ['2010-01-01', '2026-03-01'],
  ])('a custom range %s to %s is not valid', (from, to) => {
    expect(rangeOf(choice('custom', from, to), now)).toBeNull();
  });

  it('a custom range of exactly 10 years is valid, one day more is not', () => {
    expect(rangeOf(choice('custom', '2016-11-25', '2026-11-24'), now)).not.toBeNull();
    expect(rangeOf(choice('custom', '2016-11-24', '2026-11-24'), now)).toBeNull();
  });

  it('parses days strictly', () => {
    expect(parseDay('2026-11-24')?.getDate()).toBe(24);
    expect(parseDay('2026-13-01')).toBeNull();
    expect(parseDay('26-11-01')).toBeNull();
  });

  it('reads the stored choice, with the default for anything else', () => {
    expect(parseRange(null)).toEqual(DEFAULT_RANGE);
    expect(parseRange('{')).toEqual(DEFAULT_RANGE);
    expect(parseRange('null')).toEqual(DEFAULT_RANGE);
    expect(parseRange('{"preset":"nope"}')).toEqual(DEFAULT_RANGE);
    expect(parseRange('{"preset":"custom","from":"2026-01-01","to":"2026-02-01"}')).toEqual(
      choice('custom', '2026-01-01', '2026-02-01'),
    );
    expect(parseRange('{"preset":"7d","from":5}')).toEqual(choice('7d'));
  });

  it('names the export files', () => {
    expect(csvName('prs', { fromDay: '2026-11-01', toDay: '2026-11-24' })).toBe(
      'prdash-prs-2026-11-01-to-2026-11-24.csv',
    );
    expect(csvName('tickets', { fromDay: 'a', toDay: 'b' })).toBe('prdash-tickets-a-to-b.csv');
  });
});

describe('filters, tiles and the summary', () => {
  const rows = [
    row({ prId: 'A', roles: ['assigned'], additions: 5, deletions: 5, title: 'alpha' }),
    row({
      prId: 'B',
      roles: ['authored'],
      additions: 200,
      deletions: 100,
      title: 'beta',
      tickets: [
        { key: 'INP-1', kind: 'failed', status: 'In Review', retryId: 3 },
        { key: 'INP-2', kind: 'left', status: null, retryId: null },
      ],
    }),
    row({ prId: 'C', roles: ['assigned', 'authored'], additions: 5000, deletions: 1, tickets: [] }),
    row({ prId: 'D', roles: ['authored'], additions: null, deletions: null, title: 'delta' }),
    row({ prId: 'E', roles: ['reviewer'], additions: 3, deletions: 2, tickets: [] }),
  ];

  it('sums up', () => {
    expect(summary(rows)).toEqual({ total: 5, requested: 1, mine: 4, tickets: 2, failed: 1 });
    expect(summary([])).toEqual({ total: 0, requested: 0, mine: 0, tickets: 0, failed: 0 });
  });

  it('filters by size, show and search', () => {
    const ids = (size: SizeBucket, show: 'all' | 'mine' | 'review', terms: string[] = []) =>
      filterRows(rows, { size, show, terms }).map((r) => r.prId);
    expect(ids('all', 'all')).toEqual(['A', 'B', 'C', 'D', 'E']);
    expect(ids('xs', 'all')).toEqual(['A', 'E']);
    expect(ids('s', 'all')).toEqual(['B']);
    expect(ids('m', 'all')).toEqual([]);
    expect(ids('l', 'all')).toEqual(['C']);
    expect(ids('all', 'mine')).toEqual(['A', 'B', 'C', 'D']);
    expect(ids('all', 'review')).toEqual(['E']);
    expect(ids('all', 'mine', ['delta'])).toEqual(['D']);
  });

  it('counts the size steps under show and search, not under the size', () => {
    expect(historySizeCounts(rows, { show: 'all', terms: [] })).toEqual({
      all: 5,
      xs: 2,
      s: 1,
      m: 0,
      l: 1,
    });
    expect(historySizeCounts(rows, { show: 'review', terms: [] })).toEqual({
      all: 1,
      xs: 1,
      s: 0,
      m: 0,
      l: 0,
    });
  });

  it('filters by tile', () => {
    const ids = (t: Parameters<typeof applyTile>[1]) => applyTile(rows, t).map((r) => r.prId);
    expect(ids('total')).toEqual(['A', 'B', 'C', 'D', 'E']);
    expect(ids('requested')).toEqual(['E']);
    expect(ids('mine')).toEqual(['A', 'B', 'C', 'D']);
    expect(ids('tickets')).toEqual(['A', 'B', 'D']);
    expect(ids('failed')).toEqual(['B']);
  });
});

describe('csvCell', () => {
  it.each([
    ['plain', 'plain'],
    ['', ''],
    ['a,b', '"a,b"'],
    ['say "hi"', '"say ""hi"""'],
    ['two\nlines', '"two\nlines"'],
    ['cr\rhere', '"cr\rhere"'],
    ['=SUM(A1)', "'=SUM(A1)"],
    ['+1', "'+1"],
    ['-1', "'-1"],
    ['@user', "'@user"],
    ['\tTab', "'\tTab"],
    ['\rCR', `"'\rCR"`],
    ['=a,b', `"'=a,b"`],
    ['a=b', 'a=b'],
    ['  =x', '  =x'],
  ])('%j -> %j', (value, want) => expect(csvCell(value)).toBe(want));

  it('ends every row with CRLF', () => {
    expect(csv([['a', 'b,c'], ['d']])).toBe('\uFEFFa,"b,c"\r\nd\r\n');
    expect(csvCell('\uFEFFx')).toBe('\uFEFFx');
  });
});

describe('localIso', () => {
  it('is ISO 8601 with the offset of the browser, for the same moment', () => {
    const ms = Date.parse('2026-11-24T10:00:00Z');
    const text = localIso(ms);
    expect(text).toMatch(/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}[+-]\d{2}:\d{2}$/);
    expect(Date.parse(text)).toBe(ms);
  });
});

describe('the PR CSV', () => {
  it('has the columns, one row per pull request and escapes the cells', () => {
    const out = prsCsv([
      row({ title: '=HYPERLINK("x")', author: null, additions: null, deletions: null }),
      row({
        prId: 'PR_2',
        number: 8,
        title: 'Plain, with comma',
        roles: ['assigned', 'authored', 'reviewer'],
        source: 'import',
        tickets: [
          { key: 'INP-1', kind: 'left', status: null, retryId: null },
          { key: 'INP-2', kind: 'left', status: null, retryId: null },
        ],
      }),
    ]);
    const lines = out.split('\r\n');
    expect(lines[0]).toBe(
      '\uFEFF' +
        'Merged at,Repository,Number,Title,Author,Lines added,Lines removed,Role,Tickets,Source,URL',
    );
    expect(lines[1]).toContain(
      `,acme/web,7,"'=HYPERLINK(""x"")",,,,Opened by me,INP-1,dashboard,https://github.com/acme/web/pull/7`,
    );
    expect(lines[2]).toContain(
      ',acme/web,8,"Plain, with comma",ana,10,2,Assigned + Opened by me + Review requested,INP-1; INP-2,import,',
    );
    expect(lines).toHaveLength(4);
    expect(lines[3]).toBe('');
  });

  it('starts both files with one byte order mark, Thai titles included', () => {
    const t = row({ title: 'แก้ไขการเข้าสู่ระบบ' });
    for (const out of [prsCsv([t]), ticketsCsv([t]), prsCsv([])]) {
      expect(out.startsWith('\uFEFF')).toBe(true);
      expect(out.indexOf('\uFEFF', 1)).toBe(-1);
    }
    expect(prsCsv([t])).toContain('แก้ไขการเข้าสู่ระบบ');
  });

  it('is only the header for no rows', () => {
    expect(prsCsv([]).split('\r\n')).toHaveLength(2);
  });
});

describe('the tickets CSV', () => {
  it('has one row per ticket with the status of its latest merge', () => {
    const early = row({
      prId: 'A',
      number: 1,
      at: Date.parse('2026-11-01T10:00:00Z'),
      tickets: [{ key: 'INP-1', kind: 'failed', status: 'In Review', retryId: 1 }],
    });
    const late = row({
      prId: 'B',
      number: 2,
      repo: 'acme/api',
      at: Date.parse('2026-11-20T10:00:00Z'),
      tickets: [
        { key: 'INP-1', kind: 'moved', status: 'Done', retryId: null },
        { key: '=BAD-1', kind: 'left', status: null, retryId: null },
      ],
    });
    const lines = ticketsCsv([early, late]).split('\r\n');
    expect(lines[0]).toBe('\uFEFFTicket,Status,Outcome,Pull requests,Last merged at');
    expect(lines).toHaveLength(4);
    const cells = (l: string | undefined) => (l ?? '').split(',');
    // Both tickets last merged together; ties go by key.
    expect(lines[1]).toMatch(/^'=BAD-1,,left,acme\/api#2,/);
    expect(lines[2]?.startsWith('INP-1,Done,moved,acme/api#2; acme/web#1,')).toBe(true);
    expect(Date.parse(cells(lines[1])[4] ?? '')).toBe(late.at);
  });
});

describe('sortRows', () => {
  const at = (iso: string) => Date.parse(iso);
  const rows = [
    row({
      prId: 'A',
      title: 'beta',
      repo: 'acme/web',
      number: 9,
      at: at('2026-11-20T10:00:00Z'),
      additions: 5,
      deletions: 5,
    }),
    row({
      prId: 'B',
      title: 'Alpha',
      repo: 'acme/api',
      number: 3,
      at: at('2026-11-24T10:00:00Z'),
      additions: 900,
      deletions: 100,
    }),
    row({
      prId: 'C',
      title: 'gamma',
      repo: 'acme/web',
      number: 2,
      at: at('2026-11-22T10:00:00Z'),
      additions: null,
      deletions: null,
    }),
    row({
      prId: 'D',
      title: 'delta',
      repo: 'acme/api',
      number: 1,
      at: at('2026-11-22T10:00:00Z'),
      additions: 50,
      deletions: 0,
    }),
  ];
  const ids = (key: Parameters<typeof sortRows>[1], reversed = false) =>
    sortRows(rows, key, reversed).map((r) => r.prId);

  it('lists Recently merged first, newest first, ties in the incoming order', () => {
    expect(HISTORY_SORT_OPTIONS.map((o) => o.label)).toEqual([
      'Recently merged',
      'Title',
      'Repository',
      'Size of change',
    ]);
    expect(ids('merged')).toEqual(['B', 'C', 'D', 'A']);
  });

  it('sorts by title without regard to case', () => {
    expect(ids('title')).toEqual(['B', 'A', 'D', 'C']);
  });

  it('sorts by repository, then number', () => {
    expect(ids('repo')).toEqual(['D', 'B', 'C', 'A']);
  });

  it('sorts by lines changed, biggest first, an unknown size as none', () => {
    expect(ids('size')).toEqual(['B', 'D', 'A', 'C']);
  });

  it('flips the direction and keeps ties in the incoming order', () => {
    expect(ids('merged', true)).toEqual(['A', 'C', 'D', 'B']);
    expect(ids('title', true)).toEqual(['C', 'D', 'A', 'B']);
  });

  it('does not change its input', () => {
    const copy = [...rows];
    sortRows(rows, 'title', true);
    expect(rows).toEqual(copy);
  });
});

describe('range labels', () => {
  it('names a preset and a custom range', () => {
    expect(rangeButtonLabel({ preset: '30d', from: '', to: '' })).toBe('30 days');
    expect(rangeButtonLabel({ preset: '12m', from: '', to: '' })).toBe('Last 12 months');
    expect(rangeButtonLabel({ preset: 'custom', from: '2026-11-01', to: '2026-11-28' })).toBe(
      '1 Nov 2026 \u2013 28 Nov 2026',
    );
    expect(rangeButtonLabel({ preset: 'custom', from: '', to: '' })).toBe('Custom');
  });

  it('writes a day short', () => {
    expect(shortDay('2026-01-05')).toBe('5 Jan 2026');
    expect(shortDay('nope')).toBe('nope');
  });
});
