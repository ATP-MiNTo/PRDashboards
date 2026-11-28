import { QueryClientProvider } from '@tanstack/react-query';
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { HistoryImport, HistoryItem } from '@/api/client';
import { makeQueryClient } from '@/app/providers';
import { keys } from '@/api/queries';
import { DEFAULT_RANGE, RANGE_KEY, rangeOf } from '@/lib/history';
import type { ShowMode } from '@/lib/show';
import type { SizeBucket } from '@/lib/size';
import { ToastProvider } from '../Toast/Toast';

const api = vi.hoisted(() => ({
  retryTransition: vi.fn(),
  getHistory: vi.fn(),
  getHistoryImport: vi.fn(),
  startHistoryImport: vi.fn(),
  getAccounts: vi.fn(),
  download: vi.fn(),
}));
vi.mock('@/api/client', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/client')>()),
  retryTransition: api.retryTransition,
  getHistory: api.getHistory,
  getHistoryImport: api.getHistoryImport,
  startHistoryImport: api.startHistoryImport,
  getAccounts: api.getAccounts,
}));
vi.mock('@/lib/download', () => ({ downloadText: api.download }));

import { HistoryView } from './HistoryView';

const idle: HistoryImport = {
  state: 'idle',
  since: null,
  windowsDone: 0,
  windowsTotal: 0,
  imported: 0,
  finishedAt: null,
  error: null,
};

function item(id: string, number: number, over: Partial<HistoryItem> = {}): HistoryItem {
  return {
    prId: id,
    repo: 'acme/web',
    number,
    title: `Title ${number}`,
    author: 'priya',
    mergedAt: '2026-11-24T11:55:00Z',
    additions: 12,
    deletions: 3,
    roles: ['assigned'],
    source: 'dashboard',
    tickets: [
      { key: 'INP-1', status: 'Done', outcome: 'moved', retryId: null },
      { key: 'INP-2', status: 'In Review', outcome: 'left', retryId: null },
    ],
    ...over,
  };
}

interface Opts {
  items?: HistoryItem[];
  truncated?: boolean;
  terms?: string[];
  show?: ShowMode;
  size?: SizeBucket;
  status?: HistoryImport;
}

function view(opts: Opts = {}) {
  api.getHistory.mockResolvedValue({ items: opts.items ?? [], truncated: opts.truncated ?? false });
  api.getHistoryImport.mockResolvedValue(opts.status ?? idle);
  const onShow = vi.fn();
  const onSize = vi.fn();
  const client = makeQueryClient();
  const out = render(
    <QueryClientProvider client={client}>
      <ToastProvider>
        <HistoryView
          terms={opts.terms ?? []}
          show={opts.show ?? 'all'}
          onShow={onShow}
          size={opts.size ?? 'all'}
          onSize={onSize}
        />
      </ToastProvider>
    </QueryClientProvider>,
  );
  return { ...out, client, onShow, onSize };
}

const list = () => screen.getByRole('region', { name: 'Merged pull requests' });

beforeEach(() => {
  for (const f of Object.values(api)) f.mockReset();
  api.getAccounts.mockResolvedValue({
    github: { connected: true },
    jira: {
      connected: true,
      sites: [{ id: 's1', name: 'Acme', url: 'https://acme.atlassian.net' }],
      selectedSiteId: 's1',
      needsReconnect: false,
    },
  });
  window.localStorage.clear();
  vi.useFakeTimers({ toFake: ['Date'] });
  vi.setSystemTime(new Date('2026-11-24T12:00:00Z'));
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('HistoryView', () => {
  it('reads the history of the default range from the server and lists a row', async () => {
    view({ items: [item('a', 7)] });
    expect(await within(list()).findByRole('link', { name: 'Title 7' })).toHaveAttribute(
      'href',
      'https://github.com/acme/web/pull/7',
    );
    const r = rangeOf(DEFAULT_RANGE, new Date());
    expect(api.getHistory).toHaveBeenCalledWith(r?.from, r?.to);
    expect(within(list()).getByText('acme/web #7 · priya')).toBeInTheDocument();
    expect(within(list()).getByText('INP-2 left in In Review')).toBeInTheDocument();
    expect(within(list()).getByText('+12')).toBeInTheDocument();
    expect(within(list()).getByText('Merged 5m ago')).toBeInTheDocument();
    expect(within(list()).getByLabelText('1 merged')).toBeInTheDocument();
    // The ticket links to Jira from the selected site.
    expect(await screen.findByRole('link', { name: 'INP-1 moved to Done' })).toHaveAttribute(
      'href',
      'https://acme.atlassian.net/browse/INP-1',
    );
  });

  it('says what an empty range means and offers the import, without the old "until reload" words', async () => {
    view();
    expect(await screen.findByText(/Nothing merged in this range yet/)).toBeInTheDocument();
    expect(screen.queryByText(/reloaded/)).toBeNull();
    api.startHistoryImport.mockResolvedValue({ ...idle, state: 'running', windowsTotal: 12 });
    api.getHistoryImport.mockResolvedValue({ ...idle, state: 'running', windowsTotal: 12 });
    const buttons = screen.getAllByRole('button', { name: 'Import past year' });
    expect(buttons).toHaveLength(2); // the empty state and the toolbar
    fireEvent.click(buttons[0]!);
    await waitFor(() => expect(api.startHistoryImport).toHaveBeenCalledWith(undefined));
    await screen.findAllByRole('button', { name: 'Importing 1 of 12 months' });
  });

  it('shows progress, disables the button, and toasts when the import is done', async () => {
    const running: HistoryImport = { ...idle, state: 'running', windowsDone: 3, windowsTotal: 12 };
    const { client } = view({ status: running });
    const buttons = await screen.findAllByRole('button', { name: 'Importing 4 of 12 months' });
    for (const b of buttons) expect(b).toBeDisabled();
    act(() => {
      client.setQueryData(keys.historyImport, {
        ...running,
        state: 'done',
        windowsDone: 12,
        imported: 41,
        finishedAt: '2026-11-24T12:00:00Z',
      });
    });
    expect(await screen.findByText('Imported 41 pull requests')).toBeInTheDocument();
    // A finished import hides the control.
    expect(screen.queryByRole('button', { name: /Import past year|Importing/ })).toBeNull();
  });

  it('tells a failed import in words', async () => {
    const running: HistoryImport = { ...idle, state: 'running', windowsTotal: 12 };
    const { client } = view({ status: running });
    await screen.findAllByRole('button', { name: /Importing/ });
    act(() => {
      client.setQueryData(keys.historyImport, {
        ...running,
        state: 'failed',
        error: 'rate_limited',
      });
    });
    expect(await screen.findByText(/GitHub is limiting requests/)).toBeInTheDocument();
    expect(screen.getAllByRole('button', { name: 'Import past year' }).length).toBeGreaterThan(0);
  });

  it('filters with the search terms and says when nothing matches', async () => {
    view({ items: [item('a', 7), item('b', 8)], terms: ['title 8'] });
    expect(await screen.findByText('Title 8')).toBeInTheDocument();
    expect(screen.queryByText('Title 7')).toBeNull();
    expect(screen.getByLabelText('1 merged')).toBeInTheDocument();
  });

  it('says when the filters leave nothing', async () => {
    view({ items: [item('a', 7)], terms: ['zzz'] });
    expect(
      await screen.findByText('Nothing merged matches the search and the filters.'),
    ).toBeInTheDocument();
  });

  it('offers to retry a failed move', async () => {
    api.retryTransition.mockResolvedValue({ step: {} });
    view({
      items: [
        item('a', 7, {
          tickets: [{ key: 'INP-1', status: null, outcome: 'failed', retryId: 9 }],
        }),
      ],
    });
    fireEvent.click(await screen.findByRole('button', { name: 'Retry the move of INP-1' }));
    await waitFor(() => expect(api.retryTransition).toHaveBeenCalledWith(9, expect.anything()));
  });

  it('says when a pull request had no Jira link', async () => {
    view({ items: [item('a', 7, { tickets: [] })] });
    expect(await screen.findByText('No Jira link')).toBeInTheDocument();
  });

  it('warns when the range holds more than the server returns', async () => {
    view({ items: [item('a', 7)], truncated: true });
    expect(await screen.findByText(/Only the newest 5000/)).toBeInTheDocument();
  });

  it('stores a chosen preset and reads again for the new range', async () => {
    view({ items: [item('a', 7)] });
    await screen.findByText('Title 7');
    fireEvent.click(screen.getByRole('button', { name: /^Range, 30 days/ }));
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '7 days' }));
    await waitFor(() => expect(api.getHistory).toHaveBeenCalledTimes(2));
    const r = rangeOf({ preset: '7d', from: '', to: '' }, new Date());
    expect(api.getHistory).toHaveBeenLastCalledWith(r?.from, r?.to);
    expect(JSON.parse(window.localStorage.getItem(RANGE_KEY) ?? '{}')).toMatchObject({
      preset: '7d',
    });
    expect(screen.getByRole('button', { name: /^Range, 7 days/ })).toBeInTheDocument();
  });

  it('applies a range picked on the calendar, stores it and reads again', async () => {
    view({ items: [item('a', 7)] });
    await screen.findByText('Title 7');
    fireEvent.click(screen.getByRole('button', { name: /^Range,/ }));
    const pop = screen.getByRole('dialog');
    fireEvent.click(within(pop).getByRole('button', { name: '20 November 2026' }));
    fireEvent.click(within(pop).getByRole('button', { name: '10 November 2026' }));
    await waitFor(() => expect(api.getHistory).toHaveBeenCalledTimes(2));
    const custom = { preset: 'custom', from: '2026-11-10', to: '2026-11-20' } as const;
    const r = rangeOf(custom, new Date());
    expect(api.getHistory).toHaveBeenLastCalledWith(r?.from, r?.to);
    expect(JSON.parse(window.localStorage.getItem(RANGE_KEY) ?? '{}')).toEqual(custom);
    expect(screen.getByRole('button', { name: /^Range, 10 Nov 2026/ })).toHaveTextContent(
      '10 Nov 2026 \u2013 20 Nov 2026',
    );
  });

  it('has no date inputs and no range select any more', async () => {
    view({ items: [item('a', 7)] });
    await screen.findByText('Title 7');
    expect(document.querySelector('input[type="date"]')).toBeNull();
    expect(screen.queryByRole('combobox', { name: 'Range' })).toBeNull();
  });

  it('uses the stored custom range and says when a stored one is not valid', async () => {
    window.localStorage.setItem(
      RANGE_KEY,
      JSON.stringify({ preset: 'custom', from: '2026-11-01', to: '2026-11-03' }),
    );
    view({ items: [item('a', 7)] });
    await screen.findByText('Title 7');
    const r = rangeOf({ preset: 'custom', from: '2026-11-01', to: '2026-11-03' }, new Date());
    expect(api.getHistory).toHaveBeenCalledWith(r?.from, r?.to);
    cleanup();
    window.localStorage.setItem(
      RANGE_KEY,
      JSON.stringify({ preset: 'custom', from: '2026-11-05', to: '2026-10-01' }),
    );
    view({ items: [item('a', 7)] });
    expect(await screen.findByRole('alert')).toHaveTextContent('The last day must be on or after');
    expect(screen.getByText('Choose a first and a last day.')).toBeInTheDocument();
  });

  it('has the sections Size, Sort, Show and Range under the tiles, and no Hidden PRs', async () => {
    view({ items: [item('a', 7)] });
    await screen.findByText('Title 7');
    const names = ['Size', 'Sort', 'Show', 'Range'].map((l) =>
      screen.getByText(l, { selector: 'span[tabindex]' }),
    );
    for (let i = 1; i < names.length; i++) {
      expect(
        names[i - 1]!.compareDocumentPosition(names[i]!) & Node.DOCUMENT_POSITION_FOLLOWING,
      ).toBeTruthy();
    }
    const tiles = screen.getByRole('group', { name: 'Summary' });
    expect(
      tiles.compareDocumentPosition(names[0]!) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    expect(screen.queryByText('Hidden PRs')).toBeNull();
    expect(document.querySelectorAll('[class*="vline"]')).toHaveLength(3);
    // The top row keeps the export (and the import) only.
    expect(screen.getByRole('button', { name: 'Export' })).toBeInTheDocument();
  });

  it('lists every option of Range in its hint', async () => {
    view({ items: [item('a', 7)] });
    await screen.findByText('Title 7');
    act(() => screen.getByText('Range', { selector: 'span[tabindex]' }).focus());
    const tip = screen.getByRole('tooltip');
    expect(tip).toHaveTextContent('Today');
    expect(tip).toHaveTextContent('Last 12 months');
    expect(tip).toHaveTextContent('All time');
    expect(tip).toHaveTextContent('Calendar');
  });

  describe('sorting', () => {
    const items = [
      item('a', 1, { title: 'Beta', mergedAt: '2026-11-20T10:00:00Z', additions: 5, deletions: 0 }),
      item('b', 2, {
        title: 'Alpha',
        mergedAt: '2026-11-23T10:00:00Z',
        additions: 900,
        deletions: 0,
      }),
      item('c', 3, {
        title: 'Gamma',
        mergedAt: '2026-11-22T10:00:00Z',
        additions: 50,
        deletions: 0,
      }),
    ];
    const titles = () => [...list().querySelectorAll('h3')].map((h) => h.textContent);
    const sort = () => screen.getByRole('combobox', { name: 'Sort' });

    it('offers the four history sorts and starts at Recently merged', async () => {
      view({ items });
      await screen.findByText('Alpha');
      expect(
        within(sort())
          .getAllByRole('option')
          .map((o) => o.textContent),
      ).toEqual(['Recently merged', 'Title', 'Repository', 'Size of change']);
      expect(titles()).toEqual(['Alpha', 'Gamma', 'Beta']);
    });

    it('sorts by title and by size, and the arrow flips the direction', async () => {
      view({ items });
      await screen.findByText('Alpha');
      fireEvent.change(sort(), { target: { value: 'title' } });
      expect(titles()).toEqual(['Alpha', 'Beta', 'Gamma']);
      fireEvent.click(screen.getByRole('button', { name: 'Reverse sort order' }));
      expect(titles()).toEqual(['Gamma', 'Beta', 'Alpha']);
      fireEvent.click(screen.getByRole('button', { name: 'Reverse sort order' }));
      fireEvent.change(sort(), { target: { value: 'size' } });
      expect(titles()).toEqual(['Alpha', 'Gamma', 'Beta']);
    });

    it('sorts what a tile leaves', async () => {
      view({ items });
      await screen.findByText('Alpha');
      fireEvent.change(sort(), { target: { value: 'title' } });
      fireEvent.click(
        within(screen.getByRole('group', { name: 'Summary' })).getByRole('button', {
          name: /Mine/,
        }),
      );
      expect(titles()).toEqual(['Alpha', 'Beta', 'Gamma']);
    });
  });

  it('narrows with the Show switch and the size pill it is given', async () => {
    const { onShow, onSize } = view({
      items: [item('a', 7), item('b', 8, { roles: ['authored'], additions: 6000, deletions: 0 })],
    });
    await screen.findByText('Title 7');
    fireEvent.click(screen.getByRole('button', { name: /^Show, now/ }));
    expect(onShow).toHaveBeenCalledWith('mine');
    const pill = screen.getByRole('button', { name: /^Size, now All, 2\./ });
    fireEvent.click(pill);
    expect(onSize).toHaveBeenCalledWith('xs');
  });

  it('shows the count of the current size step in the pill', async () => {
    const { onSize } = view({
      items: [item('a', 7), item('b', 8, { additions: 6000, deletions: 0 })],
      size: 'l',
    });
    const pill = await screen.findByRole('button', { name: /^Size, now 5000\+, 1\./ });
    fireEvent.contextMenu(pill);
    expect(onSize).toHaveBeenCalledWith('all');
    expect(screen.getByText('Title 8')).toBeInTheDocument();
    expect(screen.queryByText('Title 7')).toBeNull();
  });

  it('lists only what the size and show it was given leave', async () => {
    view({
      items: [item('a', 7), item('b', 8, { roles: ['reviewer'], additions: 6000, deletions: 0 })],
      show: 'review',
      size: 'l',
    });
    expect(await screen.findByText('Title 8')).toBeInTheDocument();
    expect(screen.queryByText('Title 7')).toBeNull();
  });

  describe('the tiles', () => {
    const items = [
      item('a', 1),
      item('b', 2, {
        roles: ['reviewer'],
        tickets: [{ key: 'INP-3', status: null, outcome: 'failed', retryId: 4 }],
      }),
      item('c', 3, { roles: ['assigned', 'authored'], tickets: [] }),
    ];
    const tile = (name: string | RegExp) =>
      within(screen.getByRole('group', { name: 'Summary' })).getByRole('button', { name });

    it('counts what the range and the filters leave, and each tile filters the list', async () => {
      view({ items });
      await screen.findByText('Title 1');
      expect(tile(/Total PRs/)).toHaveTextContent('3');
      expect(tile(/Requested/)).toHaveTextContent('1');
      expect(tile(/Mine/)).toHaveTextContent('2');
      expect(tile(/Tickets/)).toHaveTextContent('3');
      expect(tile(/Moves failed/)).toHaveTextContent('1');

      fireEvent.click(tile(/Moves failed/));
      expect(tile(/Moves failed/)).toHaveAttribute('aria-pressed', 'true');
      expect(screen.queryByText('Title 1')).toBeNull();
      expect(screen.getByText('Title 2')).toBeInTheDocument();
      expect(screen.getByLabelText('1 merged')).toBeInTheDocument();

      fireEvent.click(tile(/Mine/));
      expect(screen.getByText('Title 1')).toBeInTheDocument();
      expect(screen.getByText('Title 3')).toBeInTheDocument();
      expect(screen.queryByText('Title 2')).toBeNull();

      fireEvent.click(tile(/Tickets/));
      expect(screen.queryByText('Title 3')).toBeNull();

      fireEvent.click(tile(/Total PRs/));
      expect(screen.getByLabelText('3 merged')).toBeInTheDocument();
    });

    it('count what the search leaves', async () => {
      view({ items, terms: ['title 2'] });
      await screen.findByText('Title 2');
      expect(tile(/Total PRs/)).toHaveTextContent('1');
      expect(tile(/Requested/)).toHaveTextContent('1');
      expect(tile(/Mine/)).toHaveTextContent('0');
    });
  });

  describe('the compact bar', () => {
    class Observer {
      static last: Observer | undefined;
      constructor(readonly cb: (e: Partial<IntersectionObserverEntry>[]) => void) {
        Observer.last = this;
      }
      observe() {}
      disconnect() {}
    }

    it('shows the same five numbers under the header once the strip is out of view, and its tiles filter', async () => {
      vi.stubGlobal('IntersectionObserver', Observer);
      view({
        items: [
          item('a', 1),
          item('b', 2, {
            tickets: [{ key: 'INP-3', status: null, outcome: 'failed', retryId: 4 }],
          }),
        ],
      });
      await screen.findByText('Title 1');
      expect(screen.queryByRole('group', { name: 'Summary, compact' })).toBeNull();
      act(() =>
        Observer.last?.cb([{ isIntersecting: false, boundingClientRect: { top: -50 } as DOMRect }]),
      );
      const bar = screen.getByRole('group', { name: 'Summary, compact' });
      expect(
        within(bar)
          .getAllByRole('button')
          .map((b) => b.textContent),
      ).toEqual(['Total PRs2', 'Requested0', 'Mine2', 'Tickets3', 'Moves failed1']);
      fireEvent.click(within(bar).getByRole('button', { name: /Moves failed/ }));
      expect(screen.queryByText('Title 1')).toBeNull();
      // Below the strip (not yet reached) it stays away.
      act(() =>
        Observer.last?.cb([{ isIntersecting: false, boundingClientRect: { top: 900 } as DOMRect }]),
      );
      expect(screen.queryByRole('group', { name: 'Summary, compact' })).toBeNull();
      act(() =>
        Observer.last?.cb([{ isIntersecting: false, boundingClientRect: { top: -10 } as DOMRect }]),
      );
      act(() =>
        Observer.last?.cb([{ isIntersecting: true, boundingClientRect: { top: 100 } as DOMRect }]),
      );
      expect(screen.queryByRole('group', { name: 'Summary, compact' })).toBeNull();
    });

    it('falls back to the scroll position without IntersectionObserver', async () => {
      vi.stubGlobal('IntersectionObserver', undefined);
      view({ items: [item('a', 1)] });
      await screen.findByText('Title 1');
      expect(screen.queryByRole('group', { name: 'Summary, compact' })).toBeNull();
      act(() => {
        Object.defineProperty(window, 'scrollY', { value: 500, configurable: true });
        window.dispatchEvent(new Event('scroll'));
      });
      expect(screen.getByRole('group', { name: 'Summary, compact' })).toBeInTheDocument();
      Object.defineProperty(window, 'scrollY', { value: 0, configurable: true });
    });
  });

  describe('the export menu', () => {
    const items = [
      item('a', 7, { title: '=cmd|x' }),
      item('b', 8, { mergedAt: '2026-11-20T10:00:00Z' }),
    ];

    it('is disabled with nothing to export', async () => {
      view();
      await screen.findByText(/Nothing merged in this range/);
      expect(screen.getByRole('button', { name: 'Export' })).toBeDisabled();
    });

    it('downloads exactly the filtered rows, named after the range', async () => {
      view({ items, terms: ['title 8'] });
      await screen.findByText('Title 8');
      fireEvent.click(screen.getByRole('button', { name: 'Export' }));
      fireEvent.click(screen.getByRole('menuitem', { name: 'PRs (CSV)' }));
      const r = rangeOf(DEFAULT_RANGE, new Date());
      expect(api.download).toHaveBeenCalledTimes(1);
      const [name, text] = api.download.mock.calls[0] as [string, string];
      expect(name).toBe(`prdash-prs-${r?.fromDay}-to-${r?.toDay}.csv`);
      expect(text.split('\r\n')).toHaveLength(3);
      expect(text).toContain('Title 8');
      expect(text).not.toContain('cmd');

      fireEvent.click(screen.getByRole('button', { name: 'Export' }));
      fireEvent.click(screen.getByRole('menuitem', { name: 'Tickets (CSV)' }));
      const [name2, text2] = api.download.mock.calls[1] as [string, string];
      expect(name2).toBe(`prdash-tickets-${r?.fromDay}-to-${r?.toDay}.csv`);
      expect(text2.startsWith('\uFEFFTicket,Status,Outcome,Pull requests,Last merged at\r\n')).toBe(
        true,
      );
      expect(text2).toContain('INP-1,Done,moved,acme/web#8,');
    });

    it('escapes a title that would be read as a formula', async () => {
      view({ items });
      await screen.findByText('=cmd|x');
      fireEvent.click(screen.getByRole('button', { name: 'Export' }));
      fireEvent.click(screen.getByRole('menuitem', { name: 'PRs (CSV)' }));
      expect((api.download.mock.calls[0] as [string, string])[1]).toContain(",'=cmd|x,");
    });
  });
});
