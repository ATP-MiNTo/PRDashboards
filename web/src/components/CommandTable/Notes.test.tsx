import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiError } from '@/api/client';
import { pr, snapshot } from '@/test-fixtures';
import { renderWithClient } from '@/test-utils';

const api = vi.hoisted(() => ({
  getSnapshot: vi.fn(),
  getSettings: vi.fn(),
  getRepos: vi.fn(),
  getAccounts: vi.fn(),
  getRetries: vi.fn(),
  getActivity: vi.fn(),
  getSetup: vi.fn(),
  getNotes: vi.fn(),
  putNote: vi.fn(),
  importNotes: vi.fn(),
}));

vi.mock('@/api/client', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/client')>()),
  ...api,
}));

class FakeEventSource {
  addEventListener() {}
  close() {}
}

import { CommandTable } from './CommandTable';

/** A server that keeps notes in memory and answers like the real one. */
function fakeServer(initial: Record<string, string> = {}) {
  const notes = { ...initial };
  api.getNotes.mockImplementation(async () => ({ notes: { ...notes } }));
  api.putNote.mockImplementation(async (id: string, text: string) => {
    if (text.trim() === '') delete notes[id];
    else notes[id] = text.trim();
    return { notes: { ...notes } };
  });
  api.importNotes.mockImplementation(async (add: Record<string, string>) => {
    for (const [id, text] of Object.entries(add)) notes[id] ??= text;
    return { notes: { ...notes } };
  });
  return notes;
}

beforeEach(() => {
  Object.values(api).forEach((f) => f.mockReset());
  localStorage.clear();
  api.getSettings.mockResolvedValue({
    polling: { githubSec: 60, jiraSec: 300 },
    theme: 'auto',
    defaultMethodForNewRepos: 'squash',
    deleteBranchAfterMerge: false,
    multiPrTickets: 'all',
    jiraSiteId: null,
    excludedStatuses: ['Done'],
  });
  api.getSnapshot.mockResolvedValue(
    snapshot([pr('a', 1, { title: 'Add login' }), pr('b', 2, { title: 'Plain fix' })]),
  );
  api.getRepos.mockResolvedValue({ repos: [] });
  api.getRetries.mockResolvedValue({ retries: [] });
  api.getActivity.mockResolvedValue({ items: [], nextCursor: null });
  api.getAccounts.mockResolvedValue({
    github: { connected: false, login: null, method: null, warning: null },
    jira: { connected: false, needsReconnect: false, sites: [], selectedSiteId: null },
  });
  api.getSetup.mockResolvedValue({
    github: { configured: true, callbackUrl: '' },
    atlassian: { configured: true, callbackUrl: '' },
  });
  vi.stubGlobal('EventSource', FakeEventSource);
});

const card = (title: string) => screen.getByText(title).closest('article')!;

describe('Notes on pull requests', () => {
  it('adds a note, shows its preview and badge, and saves it on the server', async () => {
    const server = fakeServer();
    renderWithClient(<CommandTable />);
    await screen.findByText('Add login');
    const own = within(card('Add login'));
    const snapshotCalls = api.getSnapshot.mock.calls.length;
    expect(own.queryByText('Note')).toBeNull();
    fireEvent.click(own.getByRole('button', { name: 'Add a note to #1' }));
    const dialog = screen.getByRole('dialog', { name: 'Note on acme/web #1' });
    expect(within(dialog).queryByRole('button', { name: 'Delete' })).toBeNull();
    fireEvent.change(within(dialog).getByLabelText(/^Note/), {
      target: {
        value: 'Ask Priya about the login flow, then merge after the release is cut on Friday',
      },
    });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Save' }));
    const edit = await own.findByRole('button', { name: /^Edit the note on #1: Ask Priya/ });
    expect(screen.queryByRole('dialog')).toBeNull();
    // The preview is the first 60 characters.
    expect(edit.closest('[data-tip]')).toHaveAttribute(
      'data-tip',
      'Ask Priya about the login flow, then merge after the release is'.slice(0, 60),
    );
    expect(own.getByText('Note')).toBeInTheDocument();
    expect(within(card('Plain fix')).queryByText('Note')).toBeNull();
    expect(api.putNote).toHaveBeenCalledTimes(1);
    expect(server).toEqual({
      a: 'Ask Priya about the login flow, then merge after the release is cut on Friday',
    });
    // The response replaced the notes: no second request and no snapshot fetch for the write.
    expect(api.getNotes).toHaveBeenCalledTimes(1);
    expect(api.getSnapshot).toHaveBeenCalledTimes(snapshotCalls);
    expect(localStorage.getItem('prd-notes')).toBeNull();
  });

  it('edits and deletes a note, and Cancel keeps it', async () => {
    const server = fakeServer({ a: 'first' });
    renderWithClient(<CommandTable />);
    await screen.findByText('Add login');
    const own = within(card('Add login'));
    fireEvent.click(await own.findByRole('button', { name: 'Edit the note on #1: first' }));
    let dialog = screen.getByRole('dialog', { name: 'Note on acme/web #1' });
    expect(within(dialog).getByLabelText(/^Note/)).toHaveValue('first');
    fireEvent.change(within(dialog).getByLabelText(/^Note/), { target: { value: 'second' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }));
    expect(api.putNote).not.toHaveBeenCalled();

    fireEvent.click(own.getByRole('button', { name: 'Edit the note on #1: first' }));
    dialog = screen.getByRole('dialog');
    fireEvent.change(within(dialog).getByLabelText(/^Note/), { target: { value: 'second' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Save' }));
    fireEvent.click(await own.findByRole('button', { name: 'Edit the note on #1: second' }));
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Delete' }));
    expect(await own.findByRole('button', { name: 'Add a note to #1' })).toBeInTheDocument();
    expect(own.queryByText('Note')).toBeNull();
    expect(server).toEqual({});
  });

  it('shows only the notes the server has for the pull requests listed', async () => {
    fakeServer({ a: 'kept' });
    renderWithClient(<CommandTable />);
    await screen.findByText('Add login');
    expect(
      await within(card('Add login')).findByRole('button', { name: 'Edit the note on #1: kept' }),
    ).toBeInTheDocument();
    expect(
      within(card('Plain fix')).getByRole('button', { name: 'Add a note to #2' }),
    ).toBeInTheDocument();
  });

  it('keeps the dialog open with the text and toasts when the save fails', async () => {
    fakeServer();
    api.putNote.mockRejectedValueOnce(new ApiError(500, 'internal_error'));
    renderWithClient(<CommandTable />);
    await screen.findByText('Add login');
    const own = within(card('Add login'));
    fireEvent.click(own.getByRole('button', { name: 'Add a note to #1' }));
    const dialog = screen.getByRole('dialog');
    fireEvent.change(within(dialog).getByLabelText(/^Note/), { target: { value: 'keep me' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Save' }));
    expect(await screen.findByText('The note could not be saved. Try again.')).toBeInTheDocument();
    expect(screen.getByRole('dialog')).toBeInTheDocument();
    expect(within(screen.getByRole('dialog')).getByLabelText(/^Note/)).toHaveValue('keep me');
    expect(own.queryByText('Note')).toBeNull();
    // The person can try again.
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Save' }));
    expect(await own.findByRole('button', { name: 'Edit the note on #1: keep me' })).toBeVisible();
  });
});

describe('Import of the notes an older version kept in the browser', () => {
  it('sends the notes for listed pull requests the server has none for, then removes the key', async () => {
    const server = fakeServer({ b: 'on the server' });
    localStorage.setItem(
      'prd-notes',
      JSON.stringify({ a: 'from the browser', b: 'old copy', gone: 'not listed' }),
    );
    renderWithClient(<CommandTable />);
    await screen.findByText('Add login');
    await waitFor(() => expect(localStorage.getItem('prd-notes')).toBeNull());
    expect(api.importNotes).toHaveBeenCalledTimes(1);
    expect(api.importNotes).toHaveBeenCalledWith({ a: 'from the browser' });
    expect(server).toEqual({ a: 'from the browser', b: 'on the server' });
    expect(
      await within(card('Add login')).findByRole('button', {
        name: 'Edit the note on #1: from the browser',
      }),
    ).toBeInTheDocument();
    expect(api.putNote).not.toHaveBeenCalled();
  });

  it('sends a large import in sequential chunks and removes the key after the last', async () => {
    const ids = Array.from({ length: 300 }, (_, i) => `p${i}`);
    api.getSnapshot.mockResolvedValue(
      snapshot(ids.map((id, i) => pr(id, i + 1, { title: `PR ${i}` }))),
    );
    const server = fakeServer();
    const legacy = Object.fromEntries(ids.map((id) => [id, 'x'.repeat(2000)]));
    localStorage.setItem('prd-notes', JSON.stringify(legacy));
    let inFlight = 0;
    let overlap = false;
    const impl = api.importNotes.getMockImplementation()!;
    api.importNotes.mockImplementation(async (add: Record<string, string>) => {
      overlap ||= ++inFlight > 1;
      const out = await impl(add);
      inFlight--;
      return out;
    });
    renderWithClient(<CommandTable />);
    await waitFor(() => expect(localStorage.getItem('prd-notes')).toBeNull());
    expect(api.importNotes.mock.calls.length).toBeGreaterThan(5);
    for (const [chunk] of api.importNotes.mock.calls) {
      expect(Object.keys(chunk).length).toBeLessThanOrEqual(100);
      expect(JSON.stringify({ notes: chunk }).length).toBeLessThan(49 * 1024);
    }
    expect(overlap).toBe(false);
    expect(Object.keys(server)).toHaveLength(300);
  });

  it('keeps the key when a later chunk fails', async () => {
    const ids = Array.from({ length: 120 }, (_, i) => `p${i}`);
    api.getSnapshot.mockResolvedValue(snapshot(ids.map((id, i) => pr(id, i + 1))));
    fakeServer();
    api.importNotes.mockResolvedValueOnce({ notes: {} });
    api.importNotes.mockRejectedValue(new ApiError(413, 'body_too_large'));
    localStorage.setItem(
      'prd-notes',
      JSON.stringify(Object.fromEntries(ids.map((id) => [id, 'n']))),
    );
    renderWithClient(<CommandTable />);
    await waitFor(() => expect(api.importNotes).toHaveBeenCalledTimes(2));
    expect(localStorage.getItem('prd-notes')).not.toBeNull();
  });

  it('makes no request and clears the key when the server has every note already', async () => {
    fakeServer({ a: 'server' });
    localStorage.setItem('prd-notes', JSON.stringify({ a: 'browser' }));
    renderWithClient(<CommandTable />);
    await screen.findByText('Add login');
    await waitFor(() => expect(localStorage.getItem('prd-notes')).toBeNull());
    expect(api.importNotes).not.toHaveBeenCalled();
  });

  it('keeps the key when the import fails', async () => {
    fakeServer();
    api.importNotes.mockRejectedValue(new ApiError(500, 'internal_error'));
    localStorage.setItem('prd-notes', JSON.stringify({ a: 'browser' }));
    renderWithClient(<CommandTable />);
    await screen.findByText('Add login');
    await waitFor(() => expect(api.importNotes).toHaveBeenCalledTimes(1));
    expect(JSON.parse(localStorage.getItem('prd-notes')!)).toEqual({ a: 'browser' });
  });

  it('does nothing without a stored value, and survives blocked storage', async () => {
    fakeServer();
    renderWithClient(<CommandTable />);
    await screen.findByText('Add login');
    expect(api.importNotes).not.toHaveBeenCalled();

    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
      throw new Error('blocked');
    });
    vi.spyOn(Storage.prototype, 'removeItem').mockImplementation(() => {
      throw new Error('blocked');
    });
    renderWithClient(<CommandTable />);
    expect((await screen.findAllByText('Add login')).length).toBeGreaterThan(0);
    expect(api.importNotes).not.toHaveBeenCalled();
    vi.restoreAllMocks();
  });
});
