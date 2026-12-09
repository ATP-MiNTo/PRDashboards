import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { NotificationRoutes } from '@/api/client';
import { pr, snapshot } from '@/test-fixtures';
import { renderWithClient } from '@/test-utils';

const api = vi.hoisted(() => ({
  getSettings: vi.fn(),
  putSettings: vi.fn(),
  getAccounts: vi.fn(),
  getSetup: vi.fn(),
  getRepos: vi.fn(),
  getSnapshot: vi.fn(),
  getNotifications: vi.fn(),
  getNotificationReceivers: vi.fn(),
  putNotifications: vi.fn(),
}));

vi.mock('@/api/client', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/client')>()),
  ...api,
}));

import { POLL_SAVE_MS } from '@/lib/polling';
import { SettingsContent } from './SettingsContent';

const route = (mode: 'main' | 'custom' | 'off', to: string[] = []) => ({ mode, to });
const routes = (over: Partial<NotificationRoutes['types']> = {}, main: string | null = null) =>
  ({
    main,
    types: {
      'pr.merged': route('main'),
      'ticket.moved': route('main'),
      'pr.new': route('main'),
      'ci.failed': route('main'),
      ...over,
    },
  }) as NotificationRoutes;

const receivers = [
  { id: 'illusion', name: 'Project Illusion', accepts: ['pr.merged', 'pr.new'], running: true },
  { id: 'sleepy', name: 'Sleepy', accepts: ['ci.failed', 'pr.new'], running: false },
];

/** The server: what was saved is what the next read returns. */
function serve(state: { enabled: boolean; routes: NotificationRoutes }) {
  let current = state;
  api.getNotifications.mockImplementation(() => Promise.resolve(current));
  api.putNotifications.mockImplementation((r: NotificationRoutes) => {
    current = { ...current, routes: r };
    return Promise.resolve(r);
  });
}

beforeEach(() => {
  vi.clearAllMocks();
  api.getSettings.mockResolvedValue({
    polling: { githubSec: 60, jiraSec: 300 },
    theme: 'auto',
    defaultMethodForNewRepos: 'squash',
    deleteBranchAfterMerge: false,
    multiPrTickets: 'all',
    jiraSiteId: null,
    excludedStatuses: ['Done'],
  });
  api.getAccounts.mockResolvedValue({
    github: { connected: false, login: null, method: null, warning: null },
    jira: { connected: false, needsReconnect: false, sites: [], selectedSiteId: null },
  });
  api.getSetup.mockResolvedValue({
    github: { configured: true, callbackUrl: '' },
    atlassian: { configured: true, callbackUrl: '' },
  });
  api.getRepos.mockResolvedValue({ repos: [] });
  api.getSnapshot.mockResolvedValue(snapshot([pr('a', 1)]));
  api.getNotificationReceivers.mockResolvedValue({ receivers });
});

const show = () =>
  renderWithClient(<SettingsContent onOpenRules={() => {}} off={new Set()} onOff={() => {}} />);
const section = () => screen.findByRole('region', { name: 'Notifications' });
const lastSaved = () => api.putNotifications.mock.calls.at(-1)?.[0] as NotificationRoutes;

describe('NotificationsSection', () => {
  it('is not there, and asks the hub for nothing, when HomeBase notifications are off', async () => {
    serve({ enabled: false, routes: routes() });
    show();
    await screen.findByRole('region', { name: 'Polling' });
    await waitFor(() => expect(api.getNotifications).toHaveBeenCalled());
    expect(screen.queryByRole('region', { name: 'Notifications' })).not.toBeInTheDocument();
    expect(api.getNotificationReceivers).not.toHaveBeenCalled();
  });

  it('lists the receivers once, with the ones that are not running marked', async () => {
    serve({ enabled: true, routes: routes({}, 'illusion') });
    show();
    const s = await section();
    const main = await within(s).findByRole('combobox', { name: 'Main destination' });
    await waitFor(() =>
      expect(
        within(main)
          .getAllByRole('option')
          .map((o) => o.textContent),
      ).toEqual(['None', 'Project Illusion', 'Sleepy (not running)']),
    );
    expect(main).toHaveValue('illusion');
    for (const label of ['Merge', 'Ticket move', 'New PR', 'CI failed']) {
      expect(within(s).getByRole('combobox', { name: label })).toHaveValue('main');
    }
    expect(api.getNotificationReceivers).toHaveBeenCalledTimes(1);
  });

  it('saves the main destination as soon as it is chosen, and None clears it', async () => {
    serve({ enabled: true, routes: routes() });
    show();
    const s = await section();
    const main = await within(s).findByRole('combobox', { name: 'Main destination' });
    await within(main).findByRole('option', { name: 'Sleepy (not running)' });
    fireEvent.change(main, { target: { value: 'sleepy' } });
    await waitFor(() => expect(lastSaved()?.main).toBe('sleepy'));
    expect(lastSaved().types['pr.new'].mode).toBe('main');
    expect(main).toHaveValue('sleepy');
    fireEvent.change(main, { target: { value: '' } });
    await waitFor(() => expect(lastSaved()?.main).toBeNull());
  });

  it('shows a saved main that the hub no longer lists as unavailable', async () => {
    serve({ enabled: true, routes: routes({}, 'old-app') });
    show();
    const s = await section();
    const main = await within(s).findByRole('combobox', { name: 'Main destination' });
    await within(main).findByRole('option', { name: 'old-app (unavailable)' });
    expect(main).toHaveValue('old-app');
  });

  it('switches a type between Main, Custom and Off, saving each change', async () => {
    serve({ enabled: true, routes: routes({}, 'illusion') });
    show();
    const s = await section();
    const merge = within(s).getByRole('combobox', { name: 'Merge' });
    fireEvent.change(merge, { target: { value: 'off' } });
    await waitFor(() => expect(lastSaved()?.types['pr.merged']).toEqual({ mode: 'off', to: [] }));
    fireEvent.change(merge, { target: { value: 'custom' } });
    await waitFor(() => expect(lastSaved()?.types['pr.merged'].mode).toBe('custom'));
    fireEvent.change(merge, { target: { value: 'main' } });
    await waitFor(() => expect(lastSaved()?.types['pr.merged'].mode).toBe('main'));
    expect(lastSaved().types['pr.new'].mode).toBe('main');
    expect(api.putNotifications).toHaveBeenCalledTimes(3);
  });

  it('shows only the apps that take the type in Custom, and saves the checked ones', async () => {
    serve({ enabled: true, routes: routes({ 'ci.failed': route('custom') }) });
    show();
    const s = await section();
    const group = await within(s).findByRole('group', { name: 'CI failed apps' });
    expect(within(group).getAllByRole('checkbox')).toHaveLength(1);
    const sleepy = within(group).getByRole('checkbox', { name: 'Sleepy (not running)' });
    expect(sleepy).not.toBeChecked();
    fireEvent.click(sleepy);
    await waitFor(() =>
      expect(lastSaved()?.types['ci.failed']).toEqual({ mode: 'custom', to: ['sleepy'] }),
    );
    fireEvent.click(within(group).getByRole('checkbox', { name: 'Sleepy (not running)' }));
    await waitFor(() => expect(lastSaved()?.types['ci.failed'].to).toEqual([]));
  });

  it('keeps a chosen app that is gone in the list, flagged, so it can be unchecked', async () => {
    serve({
      enabled: true,
      routes: routes({ 'pr.new': route('custom', ['illusion', 'gone-app']) }),
    });
    show();
    const s = await section();
    const group = await within(s).findByRole('group', { name: 'New PR apps' });
    expect(within(group).getByRole('checkbox', { name: 'Project Illusion' })).toBeChecked();
    const gone = within(group).getByRole('checkbox', { name: 'gone-app (unavailable)' });
    expect(gone).toBeChecked();
    fireEvent.click(gone);
    await waitFor(() => expect(lastSaved()?.types['pr.new'].to).toEqual(['illusion']));
  });

  it('says so when no app takes a type, and when the main app does not take it', async () => {
    serve({ enabled: true, routes: routes({ 'ticket.moved': route('custom') }, 'illusion') });
    show();
    const s = await section();
    expect(await within(s).findByText('No app takes Ticket move messages.')).toBeInTheDocument();
    // Project Illusion takes Merge and New PR but not CI failed
    expect(
      await within(s).findByText("Project Illusion doesn't take CI failed messages"),
    ).toBeInTheDocument();
    expect(within(s).queryByText(/doesn't take Merge/)).not.toBeInTheDocument();
    // the hint is for Main only
    fireEvent.change(within(s).getByRole('combobox', { name: 'CI failed' }), {
      target: { value: 'off' },
    });
    await waitFor(() =>
      expect(within(s).queryByText(/doesn't take CI failed/)).not.toBeInTheDocument(),
    );
  });

  it('reports a hub that does not answer and a save that failed', async () => {
    serve({ enabled: true, routes: routes({}, 'illusion') });
    api.getNotificationReceivers.mockRejectedValue(new Error('502'));
    api.putNotifications.mockRejectedValue(new Error('409'));
    show();
    const s = await section();
    expect(await within(s).findByText('Could not load the apps from HomeBase.')).toHaveAttribute(
      'role',
      'alert',
    );
    // the saved main stays selectable while the list is unknown
    expect(within(s).getByRole('combobox', { name: 'Main destination' })).toHaveValue('illusion');
    fireEvent.change(within(s).getByRole('combobox', { name: 'Merge' }), {
      target: { value: 'off' },
    });
    expect(await within(s).findByText('Could not save the notification settings.')).toHaveAttribute(
      'role',
      'alert',
    );
  });

  it('never polls: the receivers are read once however long the section stays open', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      serve({ enabled: true, routes: routes() });
      show();
      await section();
      await waitFor(() => expect(api.getNotificationReceivers).toHaveBeenCalledTimes(1));
      await vi.advanceTimersByTimeAsync(10 * 60_000);
      expect(api.getNotificationReceivers).toHaveBeenCalledTimes(1);
      expect(api.getNotifications).toHaveBeenCalledTimes(1);
    } finally {
      vi.useRealTimers();
    }
  });

  it('saves two quick changes once, with the final routes', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      serve({ enabled: true, routes: routes() });
      show();
      const s = await section();
      fireEvent.change(within(s).getByRole('combobox', { name: 'Merge' }), {
        target: { value: 'off' },
      });
      fireEvent.change(within(s).getByRole('combobox', { name: 'New PR' }), {
        target: { value: 'off' },
      });
      // shown at once, not yet sent
      expect(within(s).getByRole('combobox', { name: 'Merge' })).toHaveValue('off');
      expect(api.putNotifications).not.toHaveBeenCalled();
      await vi.advanceTimersByTimeAsync(POLL_SAVE_MS + 10);
      expect(api.putNotifications).toHaveBeenCalledTimes(1);
      expect(lastSaved().types['pr.merged'].mode).toBe('off');
      expect(lastSaved().types['pr.new'].mode).toBe('off');
    } finally {
      vi.useRealTimers();
    }
  });

  it('saves a change made during a running save once it has settled, with the newest routes', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      serve({ enabled: true, routes: routes() });
      let finish: () => void = () => {};
      api.putNotifications.mockImplementationOnce(
        (r: NotificationRoutes) =>
          new Promise((resolve) => {
            finish = () => resolve(r);
          }),
      );
      show();
      const s = await section();
      fireEvent.change(within(s).getByRole('combobox', { name: 'Merge' }), {
        target: { value: 'off' },
      });
      await vi.advanceTimersByTimeAsync(POLL_SAVE_MS + 10);
      expect(api.putNotifications).toHaveBeenCalledTimes(1);
      fireEvent.change(within(s).getByRole('combobox', { name: 'CI failed' }), {
        target: { value: 'off' },
      });
      await vi.advanceTimersByTimeAsync(POLL_SAVE_MS + 10);
      // the first save has not ended: no second request yet
      expect(api.putNotifications).toHaveBeenCalledTimes(1);
      finish();
      await vi.advanceTimersByTimeAsync(10);
      expect(api.putNotifications).toHaveBeenCalledTimes(2);
      expect(lastSaved().types['pr.merged'].mode).toBe('off');
      expect(lastSaved().types['ci.failed'].mode).toBe('off');
    } finally {
      vi.useRealTimers();
    }
  });
});
