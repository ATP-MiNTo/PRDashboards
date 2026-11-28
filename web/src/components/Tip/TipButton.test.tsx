import { act, fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { TipButton } from './TipButton';

const NOTE = 'Open pull requests that can merge now';

function setup(onClick = vi.fn()) {
  render(
    <TipButton type="button" note={NOTE} aria-pressed={false} onClick={onClick}>
      Ready 3
    </TipButton>,
  );
  return screen.getByRole('button');
}

describe('TipButton', () => {
  it('describes the button with a hidden sibling, so nothing depends on hovering', () => {
    const button = setup();
    expect(button).toHaveAccessibleDescription(NOTE);
    expect(button).toHaveAccessibleName('Ready 3');
    expect(screen.queryByText(NOTE, { selector: 'div' })).toBeNull();
  });

  it('shows the bubble on hover and hides it when the pointer leaves', () => {
    const button = setup();
    fireEvent.pointerEnter(button);
    const bubble = screen.getByText(NOTE, { selector: 'div' });
    expect(bubble).toHaveAttribute('aria-hidden', 'true');
    expect(bubble.getAttribute('style') ?? '').not.toMatch(/\bdisplay\b/);
    fireEvent.pointerLeave(button);
    expect(screen.queryByText(NOTE, { selector: 'div' })).toBeNull();
  });

  it('shows the bubble on keyboard focus, and closes it on blur and on Escape', () => {
    const button = setup();
    act(() => button.focus());
    expect(screen.getByText(NOTE, { selector: 'div' })).toBeInTheDocument();
    fireEvent.keyDown(document, { key: 'Escape' });
    expect(screen.queryByText(NOTE, { selector: 'div' })).toBeNull();
    act(() => button.blur());
    act(() => button.focus());
    act(() => button.blur());
    expect(screen.queryByText(NOTE, { selector: 'div' })).toBeNull();
  });

  it('still clicks', () => {
    const onClick = vi.fn();
    fireEvent.click(setup(onClick));
    expect(onClick).toHaveBeenCalledOnce();
  });
});
