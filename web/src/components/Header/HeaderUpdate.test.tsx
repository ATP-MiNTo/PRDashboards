import { QueryClientProvider } from '@tanstack/react-query';
import { render, screen } from '@testing-library/react';
import { createRef } from 'react';
import { describe, expect, it, vi } from 'vitest';
import { keys } from '@/api/queries';
import { makeQueryClient } from '@/app/providers';
import { availableUpdate, snapshot, updateState } from '@/test-fixtures';
import { ToastProvider } from '../Toast/Toast';

vi.mock('@/api/client', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/client')>()),
  getUpdate: vi.fn(() => new Promise(() => {})),
}));

import { Header } from './Header';

function draw(update: ReturnType<typeof updateState>) {
  const client = makeQueryClient();
  client.setQueryData(keys.update, update);
  return render(
    <QueryClientProvider client={client}>
      <ToastProvider>
        <Header
          stuck={false}
          sidebarOpen={false}
          sidebarId="side"
          onToggleSidebar={() => {}}
          burgerRef={createRef<HTMLButtonElement>()}
          query=""
          onQuery={() => {}}
          snapshot={snapshot([])}
          status={null}
          theme="light"
          mode="light"
          onTheme={() => {}}
        />
      </ToastProvider>
    </QueryClientProvider>,
  );
}

describe('Header update button', () => {
  it('is in the right pill, before the refresh circle, when an update is available', () => {
    draw(availableUpdate());
    const update = screen.getByRole('button', { name: 'Update available: version 2.14.0' });
    const refresh = screen.getByRole('button', { name: 'Refresh' });
    expect(update.compareDocumentPosition(refresh) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(update.parentElement).toBe(refresh.parentElement?.parentElement);
  });

  it('is not there without an update, or outside the desktop app', () => {
    draw(updateState({ state: 'none' }));
    expect(screen.queryByRole('button', { name: /Update available/ })).toBeNull();
  });

  it('is not there when updates are not supported', () => {
    draw(availableUpdate({ supported: false }));
    expect(screen.queryByRole('button', { name: /Update available/ })).toBeNull();
  });
});
