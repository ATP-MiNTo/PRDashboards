import { QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import type { ReactElement } from 'react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiError, type UpdateState } from '@/api/client';
import { keys } from '@/api/queries';
import { makeQueryClient } from '@/app/providers';
import { availableUpdate, updateState } from '@/test-fixtures';
import { ToastProvider } from '../Toast/Toast';

const api = vi.hoisted(() => ({
  getUpdate: vi.fn(),
  checkUpdate: vi.fn(),
  installUpdate: vi.fn(),
  putUpdatePause: vi.fn(),
}));
vi.mock('@/api/client', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/client')>()),
  ...api,
}));

import { UpdateButton } from './UpdateButton';
import { INSTALLING_TEXT, NOT_INSTALLABLE_HINT, PAUSE_NOTE, UpdateDialog } from './UpdateDialog';
import { PAUSED_TEXT, UpdatesSection } from './UpdatesSection';

function draw(ui: ReactElement, state: UpdateState | undefined) {
  const client = makeQueryClient();
  if (state) client.setQueryData(keys.update, state);
  const view = render(
    <QueryClientProvider client={client}>
      <ToastProvider>{ui}</ToastProvider>
    </QueryClientProvider>,
  );
  return { client, ...view };
}

beforeEach(() => {
  for (const f of Object.values(api)) f.mockReset();
  api.getUpdate.mockResolvedValue(updateState());
});

describe('UpdateButton', () => {
  it('shows the circle with the version in its name when an update is available', () => {
    draw(<UpdateButton />, availableUpdate());
    const b = screen.getByRole('button', { name: 'Update available: version 2.14.0' });
    expect(b).toHaveAttribute('aria-haspopup', 'dialog');
    expect(b.querySelector('[aria-hidden="true"]')).not.toBeNull();
  });

  it.each([
    ['not supported', availableUpdate({ supported: false })],
    ['idle', updateState()],
    ['checking', updateState({ state: 'checking' })],
    ['none', updateState({ state: 'none' })],
    ['installing', availableUpdate({ state: 'installing' })],
    ['error', updateState({ state: 'error', message: 'x' })],
  ])('is hidden when %s', (_n, state) => {
    draw(<UpdateButton />, state);
    expect(screen.queryByRole('button')).toBeNull();
  });

  it('is hidden before the state is known', () => {
    api.getUpdate.mockReturnValue(new Promise(() => {}));
    draw(<UpdateButton />, undefined);
    expect(screen.queryByRole('button')).toBeNull();
  });

  it('opens the dialog, and Later closes it', () => {
    draw(<UpdateButton />, availableUpdate());
    fireEvent.click(screen.getByRole('button', { name: /Update available/ }));
    expect(screen.getByRole('dialog', { name: 'Update to 2.14.0' })).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Later' }));
    expect(screen.queryByRole('dialog')).toBeNull();
  });
});

describe('UpdateDialog', () => {
  it('shows the title, the version line and every entry newest first as plain text', () => {
    draw(<UpdateDialog onClose={() => {}} />, availableUpdate());
    const dialog = screen.getByRole('dialog', { name: 'Update to 2.14.0' });
    expect(within(dialog).getByText('You have 2.12.0')).toBeInTheDocument();
    const heads = within(dialog)
      .getAllByRole('heading', { level: 4 })
      .map((h) => h.textContent);
    expect(heads).toEqual(['2.14.0 · 2026-12-20', '2.13.0']);
    expect(
      within(dialog)
        .getAllByRole('heading', { level: 5 })
        .map((h) => h.textContent),
    ).toEqual(['Added', 'Fixed', 'Changed']);
    expect(
      within(dialog)
        .getAllByRole('listitem')
        .map((l) => l.textContent),
    ).toEqual(['Dark icons', 'Search <b>by</b> author', 'A crash on start', 'Faster refresh']);
    // markup in a note stays text
    expect(dialog.querySelector('b')).toBeNull();
  });

  it('shows only the version line when there are no entries', () => {
    draw(<UpdateDialog onClose={() => {}} />, availableUpdate({ entries: [] }));
    const dialog = screen.getByRole('dialog');
    expect(within(dialog).getByText('You have 2.12.0')).toBeInTheDocument();
    expect(within(dialog).queryByRole('heading', { level: 4 })).toBeNull();
    expect(within(dialog).queryByRole('list')).toBeNull();
  });

  it('skips the heading of a group without a title', () => {
    draw(
      <UpdateDialog onClose={() => {}} />,
      availableUpdate({
        entries: [{ version: '2.14.0', date: '', groups: [{ title: '', items: ['One'] }] }],
      }),
    );
    expect(screen.queryByRole('heading', { level: 5 })).toBeNull();
    expect(screen.getByText('One')).toBeInTheDocument();
  });

  it('installs and shows that the app will restart', async () => {
    api.installUpdate.mockResolvedValue(availableUpdate({ state: 'installing' }));
    const onClose = vi.fn();
    draw(<UpdateDialog onClose={onClose} />, availableUpdate());
    fireEvent.click(screen.getByRole('button', { name: 'Update and restart' }));
    await waitFor(() => expect(api.installUpdate).toHaveBeenCalledTimes(1));
    expect(await screen.findByText(INSTALLING_TEXT)).toBeInTheDocument();
    for (const name of ['Update and restart', 'Later', 'Pause auto-update']) {
      expect(screen.getByRole('button', { name })).toBeDisabled();
    }
    // Escape and the scrim do nothing while it installs
    fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' });
    fireEvent.click(screen.getByTestId('modal-scrim'));
    expect(onClose).not.toHaveBeenCalled();
  });

  it('follows the event stream into the installing state', () => {
    const { client } = draw(<UpdateDialog onClose={() => {}} />, availableUpdate());
    expect(screen.queryByText(INSTALLING_TEXT)).toBeNull();
    client.setQueryData(keys.update, availableUpdate({ state: 'installing' }));
    return screen.findByText(INSTALLING_TEXT);
  });

  it('says a merge or refresh is running when the server answers update_busy', async () => {
    api.installUpdate.mockRejectedValue(new ApiError(409, 'update_busy'));
    draw(<UpdateDialog onClose={() => {}} />, availableUpdate());
    fireEvent.click(screen.getByRole('button', { name: 'Update and restart' }));
    expect(
      await screen.findByText(/merge, a transition or a refresh is running/),
    ).toBeInTheDocument();
    expect(screen.queryByText(INSTALLING_TEXT)).toBeNull();
    expect(screen.getByRole('button', { name: 'Update and restart' })).toBeEnabled();
  });

  it('says so for another refusal', async () => {
    api.installUpdate.mockRejectedValue(new ApiError(409, 'update_none'));
    draw(<UpdateDialog onClose={() => {}} />, availableUpdate());
    fireEvent.click(screen.getByRole('button', { name: 'Update and restart' }));
    expect(await screen.findByText('No update is available.')).toBeInTheDocument();
  });

  it('cannot install a copy that HomeBase runs, and says why', () => {
    draw(<UpdateDialog onClose={() => {}} />, availableUpdate({ installable: false }));
    const b = screen.getByRole('button', { name: 'Update and restart' });
    expect(b).toBeDisabled();
    expect(b).toHaveAccessibleDescription(NOT_INSTALLABLE_HINT);
    fireEvent.click(b);
    expect(api.installUpdate).not.toHaveBeenCalled();
  });

  it('shows no hint when it can install', () => {
    draw(<UpdateDialog onClose={() => {}} />, availableUpdate());
    expect(screen.queryByText(NOT_INSTALLABLE_HINT)).toBeNull();
    expect(screen.getByRole('button', { name: 'Update and restart' })).toBeEnabled();
  });

  it('pauses the automatic checks and closes', async () => {
    api.putUpdatePause.mockResolvedValue(availableUpdate({ paused: true }));
    const onClose = vi.fn();
    const { client } = draw(<UpdateDialog onClose={onClose} />, availableUpdate());
    const b = screen.getByRole('button', { name: 'Pause auto-update' });
    expect(b).toHaveAccessibleDescription(PAUSE_NOTE);
    fireEvent.click(b);
    await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1));
    expect(api.putUpdatePause).toHaveBeenCalledWith(true);
    expect((client.getQueryData(keys.update) as UpdateState).paused).toBe(true);
  });

  it('keeps the dialog open and tells when the pause fails', async () => {
    api.putUpdatePause.mockRejectedValue(new ApiError(500, 'internal_error'));
    const onClose = vi.fn();
    draw(<UpdateDialog onClose={onClose} />, availableUpdate());
    fireEvent.click(screen.getByRole('button', { name: 'Pause auto-update' }));
    expect(await screen.findByText('Something went wrong. Try again.')).toBeInTheDocument();
    expect(onClose).not.toHaveBeenCalled();
  });

  it('closes with Later, Close and Escape', () => {
    const onClose = vi.fn();
    draw(<UpdateDialog onClose={onClose} />, availableUpdate());
    fireEvent.click(screen.getByRole('button', { name: 'Later' }));
    fireEvent.click(screen.getByRole('button', { name: 'Close' }));
    fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' });
    expect(onClose).toHaveBeenCalledTimes(3);
  });

  it('renders nothing before the state is known', () => {
    api.getUpdate.mockReturnValue(new Promise(() => {}));
    draw(<UpdateDialog onClose={() => {}} />, undefined);
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it('titles a dialog whose update went away without a version', () => {
    draw(<UpdateDialog onClose={() => {}} />, updateState({ state: 'none' }));
    expect(screen.getByRole('dialog', { name: 'Update' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Update and restart' })).toBeDisabled();
  });
});

describe('UpdatesSection', () => {
  it('renders nothing when updates are not supported', () => {
    draw(<UpdatesSection />, updateState({ supported: false }));
    expect(screen.queryByRole('region', { name: 'Updates' })).toBeNull();
  });

  it('shows the version, the status, the last check and that the checks are on', () => {
    draw(<UpdatesSection />, updateState({ state: 'none', lastChecked: '2026-12-17T09:00:00Z' }));
    const s = screen.getByRole('region', { name: 'Updates' });
    expect(within(s).getByText('Version 2.12.0')).toBeInTheDocument();
    expect(within(s).getByText('You are up to date.')).toBeInTheDocument();
    expect(within(s).getByText(/Last checked/)).toBeInTheDocument();
    expect(within(s).getByText('On')).toBeInTheDocument();
    expect(within(s).queryByRole('button', { name: 'Resume' })).toBeNull();
    expect(within(s).queryByRole('button', { name: "See what's new" })).toBeNull();
  });

  it.each([
    ['idle', updateState(), 'No check yet.'],
    ['checking', updateState({ state: 'checking' }), 'Checking for updates…'],
    ['available', availableUpdate(), 'Version 2.14.0 is available.'],
    ['installing', availableUpdate({ state: 'installing' }), INSTALLING_TEXT],
    ['error', updateState({ state: 'error', message: 'No network' }), 'No network'],
    ['error without text', updateState({ state: 'error' }), 'The update check failed.'],
  ])('says the %s state', (_n, state, text) => {
    draw(<UpdatesSection />, state);
    expect(screen.getByText(text)).toBeInTheDocument();
  });

  it('checks now, and disables the button while checking or installing', async () => {
    api.checkUpdate.mockResolvedValue(updateState({ state: 'checking' }));
    const { client } = draw(<UpdatesSection />, updateState());
    fireEvent.click(screen.getByRole('button', { name: 'Check now' }));
    await waitFor(() => expect(api.checkUpdate).toHaveBeenCalledTimes(1));
    await waitFor(() => expect(screen.getByRole('button', { name: 'Check now' })).toBeDisabled());
    expect((client.getQueryData(keys.update) as UpdateState).state).toBe('checking');
  });

  it.each(['checking', 'installing'] as const)('disables Check now while %s', (state) => {
    draw(<UpdatesSection />, updateState({ state }));
    expect(screen.getByRole('button', { name: 'Check now' })).toBeDisabled();
  });

  it('shows that the checks are paused and resumes them', async () => {
    api.putUpdatePause.mockResolvedValue(updateState({ paused: false }));
    draw(<UpdatesSection />, updateState({ paused: true }));
    expect(screen.getByText(PAUSED_TEXT)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Resume' }));
    await waitFor(() => expect(api.putUpdatePause).toHaveBeenCalledWith(false));
    await waitFor(() => expect(screen.getByText('On')).toBeInTheDocument());
    expect(screen.queryByRole('button', { name: 'Resume' })).toBeNull();
  });

  it('keeps Check now working while paused', () => {
    api.checkUpdate.mockResolvedValue(updateState({ state: 'checking', paused: true }));
    draw(<UpdatesSection />, updateState({ paused: true }));
    expect(screen.getByRole('button', { name: 'Check now' })).toBeEnabled();
  });

  it("opens what's new when an update is available", () => {
    draw(<UpdatesSection />, availableUpdate());
    fireEvent.click(screen.getByRole('button', { name: "See what's new" }));
    expect(screen.getByRole('dialog', { name: 'Update to 2.14.0' })).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Later' }));
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it('says when the update service cannot be reached', async () => {
    api.checkUpdate.mockRejectedValue(new ApiError(500, 'internal_error'));
    draw(<UpdatesSection />, updateState());
    fireEvent.click(screen.getByRole('button', { name: 'Check now' }));
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Could not reach the update service.',
    );
  });
});
