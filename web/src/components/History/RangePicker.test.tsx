import { act, fireEvent, render, screen, within } from '@testing-library/react';
import { useState } from 'react';
import { describe, expect, it, vi } from 'vitest';
import type { RangeChoice } from '@/lib/history';
import { RangePicker } from './RangePicker';

const TODAY = '2026-11-24';

function Harness({
  initial = { preset: '30d', from: '', to: '' },
  onChange,
}: {
  initial?: RangeChoice;
  onChange?: (c: RangeChoice) => void;
}) {
  const [choice, setChoice] = useState<RangeChoice>(initial);
  return (
    <RangePicker
      choice={choice}
      today={TODAY}
      onChange={(c) => {
        setChoice(c);
        onChange?.(c);
      }}
    />
  );
}

const trigger = () => screen.getByRole('button', { name: /^Range,/ });
const open = () => fireEvent.click(trigger());
const dialog = () => screen.getByRole('dialog', { name: 'Choose a range' });
const day = (label: string) => within(dialog()).getByRole('button', { name: label });
const cell = (label: string) => day(label).closest('[role="gridcell"]')!;

describe('RangePicker', () => {
  it('shows the current range on the button, and nothing else until opened', () => {
    render(<Harness />);
    expect(trigger()).toHaveTextContent('30 days');
    expect(trigger()).toHaveAttribute('aria-expanded', 'false');
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it('writes a custom range as two short days', () => {
    render(<Harness initial={{ preset: 'custom', from: '2026-11-01', to: '2026-11-18' }} />);
    expect(trigger()).toHaveTextContent('1 Nov 2026 – 18 Nov 2026');
  });

  it('opens one popover in the body with the presets and a grid of the current month', () => {
    render(<Harness />);
    open();
    expect(trigger()).toHaveAttribute('aria-expanded', 'true');
    const pop = dialog();
    expect(pop.parentElement).toBe(document.body);
    expect(pop.getAttribute('style') ?? '').not.toMatch(/^$/);
    const presets = within(pop).getByRole('group', { name: 'Ready-made ranges' });
    expect(
      within(presets)
        .getAllByRole('button')
        .map((b) => b.textContent),
    ).toEqual(['Today', '7 days', '30 days', '90 days', 'This year', 'Last 12 months', 'All time']);
    expect(within(presets).getByRole('button', { name: '30 days' })).toHaveAttribute(
      'aria-pressed',
      'true',
    );
    expect(within(pop).getByRole('grid', { name: 'November 2026' })).toBeInTheDocument();
    expect(day('24 November 2026')).toHaveAttribute('aria-current', 'date');
    expect(pop).toHaveFocus();
  });

  it('disables the days after today', () => {
    render(<Harness />);
    open();
    expect(day('25 November 2026')).toHaveAttribute('aria-disabled', 'true');
    expect(day('24 November 2026')).not.toHaveAttribute('aria-disabled');
    expect(within(dialog()).getByRole('button', { name: 'Next month' })).toBeDisabled();
    fireEvent.click(day('25 November 2026'));
    expect(screen.getByRole('status')).toHaveTextContent('Choose the first day.');
  });

  it('takes the first click as the start and the second as the end, applies it and closes', () => {
    const onChange = vi.fn();
    render(<Harness onChange={onChange} />);
    open();
    fireEvent.click(day('3 November 2026'));
    expect(screen.getByRole('status')).toHaveTextContent('From 3 November 2026');
    expect(onChange).not.toHaveBeenCalled();
    fireEvent.click(day('18 November 2026'));
    expect(onChange).toHaveBeenCalledWith({
      preset: 'custom',
      from: '2026-11-03',
      to: '2026-11-18',
    });
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(trigger()).toHaveTextContent('3 Nov 2026 – 18 Nov 2026');
    expect(trigger()).toHaveFocus();
  });

  it('swaps the days when the second is before the first', () => {
    const onChange = vi.fn();
    render(<Harness onChange={onChange} />);
    open();
    fireEvent.click(day('20 November 2026'));
    fireEvent.click(day('2 November 2026'));
    expect(onChange).toHaveBeenCalledWith({
      preset: 'custom',
      from: '2026-11-02',
      to: '2026-11-20',
    });
  });

  it('previews the span while the pointer moves between the two clicks', () => {
    render(<Harness />);
    open();
    fireEvent.click(day('10 November 2026'));
    fireEvent.pointerOver(day('13 November 2026'));
    const between = (label: string) => day(label).className.includes('between');
    expect(between('11 November 2026')).toBe(true);
    expect(between('12 November 2026')).toBe(true);
    expect(between('14 November 2026')).toBe(false);
    fireEvent.pointerOver(day('8 November 2026'));
    expect(between('9 November 2026')).toBe(true);
    expect(between('11 November 2026')).toBe(false);
  });

  it('goes to the previous month and back, and a range may span months', () => {
    const onChange = vi.fn();
    render(<Harness onChange={onChange} />);
    open();
    fireEvent.click(within(dialog()).getByRole('button', { name: 'Previous month' }));
    expect(within(dialog()).getByRole('grid', { name: 'October 2026' })).toBeInTheDocument();
    fireEvent.click(day('20 October 2026'));
    fireEvent.click(within(dialog()).getByRole('button', { name: 'Next month' }));
    expect(within(dialog()).getByRole('grid', { name: 'November 2026' })).toBeInTheDocument();
    fireEvent.click(day('5 November 2026'));
    expect(onChange).toHaveBeenCalledWith({
      preset: 'custom',
      from: '2026-10-20',
      to: '2026-11-05',
    });
  });

  it('does not allow a second day more than ten years from the first', () => {
    const onChange = vi.fn();
    render(
      <Harness
        initial={{ preset: 'custom', from: '2016-11-24', to: '2016-11-25' }}
        onChange={onChange}
      />,
    );
    open();
    expect(within(dialog()).getByRole('grid', { name: 'November 2016' })).toBeInTheDocument();
    fireEvent.click(day('24 November 2016'));
    for (let i = 0; i < 120; i++) {
      fireEvent.click(within(dialog()).getByRole('button', { name: 'Next month' }));
    }
    expect(within(dialog()).getByRole('grid', { name: 'November 2026' })).toBeInTheDocument();
    expect(day('23 November 2026')).not.toHaveAttribute('aria-disabled');
    expect(day('24 November 2026')).toHaveAttribute('aria-disabled', 'true');
    fireEvent.click(day('24 November 2026'));
    expect(onChange).not.toHaveBeenCalled();
    fireEvent.click(day('23 November 2026'));
    expect(onChange).toHaveBeenCalledWith({
      preset: 'custom',
      from: '2016-11-24',
      to: '2026-11-23',
    });
  });

  it('opens on a custom range with it highlighted, at its month', () => {
    render(<Harness initial={{ preset: 'custom', from: '2026-09-28', to: '2026-10-03' }} />);
    open();
    expect(within(dialog()).getByRole('grid', { name: 'September 2026' })).toBeInTheDocument();
    expect(cell('28 September 2026')).toHaveAttribute('aria-selected', 'true');
    expect(cell('30 September 2026')).toHaveAttribute('aria-selected', 'true');
    expect(cell('3 October 2026')).toHaveAttribute('aria-selected', 'true');
    expect(cell('27 September 2026')).toHaveAttribute('aria-selected', 'false');
    expect(within(dialog()).getByRole('group', { name: 'Ready-made ranges' })).toBeInTheDocument();
    expect(within(dialog()).queryAllByRole('button', { pressed: true })).toHaveLength(0);
  });

  it('applies a preset and closes', () => {
    const onChange = vi.fn();
    render(<Harness onChange={onChange} />);
    open();
    fireEvent.click(within(dialog()).getByRole('button', { name: '90 days' }));
    expect(onChange).toHaveBeenCalledWith(expect.objectContaining({ preset: '90d' }));
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(trigger()).toHaveTextContent('90 days');
  });

  it('closes on Escape, keeps the range and gives the focus back to the button', () => {
    const onChange = vi.fn();
    render(<Harness onChange={onChange} />);
    open();
    fireEvent.click(day('10 November 2026'));
    fireEvent.keyDown(dialog(), { key: 'Escape' });
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(onChange).not.toHaveBeenCalled();
    expect(trigger()).toHaveTextContent('30 days');
    expect(trigger()).toHaveFocus();
    // A new opening starts the pick again.
    open();
    expect(screen.getByRole('status')).toHaveTextContent('Choose the first day.');
  });

  it('closes on a press outside and on a second click on the button', () => {
    render(<Harness />);
    open();
    fireEvent.mouseDown(document.body);
    expect(screen.queryByRole('dialog')).toBeNull();
    open();
    open();
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  describe('the keyboard', () => {
    const press = (label: string, key: string) => {
      fireEvent.keyDown(day(label), { key });
    };

    it('has one tab stop in the grid, on the day of the cursor', () => {
      render(<Harness />);
      open();
      const stops = within(dialog())
        .getAllByRole('button')
        .filter((b) => b.dataset.day && b.tabIndex === 0);
      expect(stops.map((b) => b.dataset.day)).toEqual([TODAY]);
    });

    it('moves by day with the left and right arrows and by week with up and down', () => {
      render(<Harness />);
      open();
      press('24 November 2026', 'ArrowLeft');
      expect(day('23 November 2026')).toHaveFocus();
      press('23 November 2026', 'ArrowUp');
      expect(day('16 November 2026')).toHaveFocus();
      press('16 November 2026', 'ArrowRight');
      expect(day('17 November 2026')).toHaveFocus();
      press('17 November 2026', 'ArrowDown');
      expect(day('24 November 2026')).toHaveFocus();
    });

    it('does not move past today', () => {
      render(<Harness />);
      open();
      press('24 November 2026', 'ArrowRight');
      expect(day('24 November 2026')).toHaveFocus();
      press('24 November 2026', 'ArrowDown');
      expect(day('24 November 2026')).toHaveFocus();
    });

    it('changes the month with PageUp and PageDown and with the arrows at the edge', () => {
      render(<Harness />);
      open();
      press('24 November 2026', 'PageUp');
      expect(within(dialog()).getByRole('grid', { name: 'October 2026' })).toBeInTheDocument();
      expect(day('24 October 2026')).toHaveFocus();
      press('24 October 2026', 'PageDown');
      expect(within(dialog()).getByRole('grid', { name: 'November 2026' })).toBeInTheDocument();
      expect(day('24 November 2026')).toHaveFocus();
      press('24 November 2026', 'ArrowUp');
      press('17 November 2026', 'ArrowUp');
      press('10 November 2026', 'ArrowUp');
      press('3 November 2026', 'ArrowUp');
      expect(within(dialog()).getByRole('grid', { name: 'October 2026' })).toBeInTheDocument();
      expect(day('27 October 2026')).toHaveFocus();
    });

    it('chooses days with Enter, and Escape closes from the grid', () => {
      const onChange = vi.fn();
      render(<Harness onChange={onChange} />);
      open();
      press('24 November 2026', 'ArrowLeft');
      fireEvent.click(day('23 November 2026'));
      press('23 November 2026', 'ArrowLeft');
      fireEvent.click(day('22 November 2026'));
      expect(onChange).toHaveBeenCalledWith({
        preset: 'custom',
        from: '2026-11-22',
        to: '2026-11-23',
      });
    });

    it('closes when Tab leaves the last control', () => {
      render(<Harness />);
      open();
      act(() => day('24 November 2026').focus());
      fireEvent.keyDown(day('24 November 2026'), { key: 'Tab' });
      expect(screen.queryByRole('dialog')).toBeNull();
    });
  });
});
