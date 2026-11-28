import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { SizeTabs } from './SizeTabs';

const counts = { all: 20, small: 12, medium: 5, large: 2 };

describe('SizeTabs', () => {
  it('is a labelled group of toggle buttons with their counts and thresholds', () => {
    render(<SizeTabs value="small" onChange={vi.fn()} counts={counts} />);
    expect(screen.getByRole('group', { name: 'Size' })).toBeInTheDocument();
    expect(screen.queryByRole('tablist')).toBeNull();
    const names = screen.getAllByRole('button').map((b) => b.textContent);
    expect(names).toEqual(['All 20', 'Small 12', 'Medium 5', 'Large 2']);
    expect(screen.getByRole('button', { name: 'Small 12' })).toHaveAttribute(
      'title',
      'under 100 lines changed',
    );
    expect(screen.getByRole('button', { name: 'Medium 5' })).toHaveAttribute(
      'title',
      '100 to 400 lines changed',
    );
    expect(screen.getByRole('button', { name: 'Large 2' })).toHaveAttribute(
      'title',
      'over 400 lines changed',
    );
  });

  it('marks only the current tab as pressed', () => {
    render(<SizeTabs value="medium" onChange={vi.fn()} counts={counts} />);
    const pressed = screen
      .getAllByRole('button')
      .filter((b) => b.getAttribute('aria-pressed') === 'true')
      .map((b) => b.textContent);
    expect(pressed).toEqual(['Medium 5']);
  });

  it('reports the chosen tab', () => {
    const onChange = vi.fn();
    render(<SizeTabs value="all" onChange={onChange} counts={counts} />);
    fireEvent.click(screen.getByRole('button', { name: 'Large 2' }));
    expect(onChange).toHaveBeenCalledWith('large');
  });
});
