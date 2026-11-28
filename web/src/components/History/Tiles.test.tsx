import { act, fireEvent, render, screen, within } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import type { HistorySummary } from '@/lib/history';
import { StatStrip, CompactStats, TILES } from '../CommandTable/StatStrip';
import { Tiles } from './Tiles';

const history: HistorySummary = { total: 4, requested: 1, mine: 3, tickets: 5, failed: 2 };
const list = { showing: 7, ready: 2, running: 1, blocked: 3, draft: 1, stale: 0, stacks: 1 };

describe('the tiles explain themselves', () => {
  it('describes each tile of the list, on hover and on keyboard focus', () => {
    render(<StatStrip stats={list} filter="all" onFilter={vi.fn()} />);
    const strip = screen.getByRole('group', { name: 'Summary' });
    for (const t of TILES) {
      const tile = within(strip).getByRole('button', { name: new RegExp(`^${t.label}`) });
      expect(tile).toHaveAccessibleDescription(t.note);
      expect(t.note.length).toBeGreaterThan(10);
    }
    const ready = within(strip).getByRole('button', { name: /^Ready to merge/ });
    expect(ready).toHaveAccessibleDescription(/can merge now/);
    fireEvent.pointerEnter(ready);
    expect(screen.getByText(/can merge now/, { selector: 'div' })).toBeInTheDocument();
    fireEvent.pointerLeave(ready);
    act(() => ready.focus());
    expect(screen.getByText(/can merge now/, { selector: 'div' })).toBeInTheDocument();
  });

  it('keeps the click-to-filter of a list tile and its pressed state', () => {
    const onFilter = vi.fn();
    render(<StatStrip stats={list} filter="blocked" onFilter={onFilter} />);
    const blocked = screen.getByRole('button', { name: /^Blocked/ });
    expect(blocked).toHaveAttribute('aria-pressed', 'true');
    fireEvent.click(screen.getByRole('button', { name: /^Draft/ }));
    expect(onFilter).toHaveBeenCalledWith('draft');
  });

  it('describes the compact tiles and keeps their names', () => {
    render(<CompactStats stats={list} filter="all" onFilter={vi.fn()} />);
    const ready = screen.getByRole('button', { name: 'Ready: 2, ready to merge' });
    expect(ready).toHaveAccessibleDescription(/can merge now/);
  });

  it('describes each History tile, in both the strip and the compact bar', () => {
    const onTile = vi.fn();
    render(
      <>
        <Tiles stats={history} tile="total" onTile={onTile} label="Summary" />
        <Tiles stats={history} tile="total" onTile={onTile} label="Summary, compact" compact />
      </>,
    );
    for (const label of ['Summary', 'Summary, compact']) {
      const group = screen.getByRole('group', { name: label });
      const failed = within(group).getByRole('button', { name: /Moves failed/ });
      expect(failed).toHaveAccessibleDescription(/ticket failed/);
      expect(within(group).getByRole('button', { name: /Requested/ })).toHaveAccessibleDescription(
        /asked to review/,
      );
    }
    fireEvent.click(
      within(screen.getByRole('group', { name: 'Summary' })).getByRole('button', {
        name: /Tickets/,
      }),
    );
    expect(onTile).toHaveBeenCalledWith('tickets');
  });
});
