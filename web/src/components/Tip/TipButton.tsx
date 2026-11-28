import {
  memo,
  useCallback,
  useEffect,
  useId,
  useRef,
  useState,
  type ButtonHTMLAttributes,
} from 'react';
import { createPortal } from 'react-dom';
import { usePopover } from '../Dropdown/usePopover';
import styles from './Tip.module.css';

/** Whether a focus came from the keyboard. Where the browser cannot tell, it counts as one. */
function keyboardFocus(el: Element): boolean {
  try {
    return el.matches(':focus-visible');
  } catch {
    return true;
  }
}

interface Props extends ButtonHTMLAttributes<HTMLButtonElement> {
  /** What the button's number or state means, shown while hovered or keyboard focused. */
  note: string;
}

/**
 * A button with a short explanation. The text is the button's accessible description (an
 * `aria-describedby` to a visually hidden sibling), so nothing depends on hovering; the bubble is a
 * dark note portalled under the button, placed by `usePopover`, shown on hover and on keyboard
 * focus and closed by Escape. Only the button that has the pointer or the focus renders a bubble.
 * The button's own children and name are untouched; the description is a sibling, not content.
 */
export const TipButton = memo(function TipButton({ note, onKeyDown, ...rest }: Props) {
  const id = useId();
  const button = useRef<HTMLButtonElement>(null);
  const [hover, setHover] = useState(false);
  const [focus, setFocus] = useState(false);
  const open = hover || focus;
  const setOpen = useCallback((next: boolean) => {
    if (!next) {
      setHover(false);
      setFocus(false);
    }
  }, []);
  const { place } = usePopover(open, button, setOpen, { side: 'auto', gap: 6, matchWidth: false });

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOpen(false);
    };
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  }, [open, setOpen]);

  return (
    <>
      <button
        {...rest}
        ref={button}
        aria-describedby={id}
        onKeyDown={onKeyDown}
        onPointerEnter={() => setHover(true)}
        onPointerLeave={() => setHover(false)}
        onFocus={(e) => setFocus(keyboardFocus(e.currentTarget))}
        onBlur={() => setFocus(false)}
      />
      <span id={id} className={styles.described}>
        {note}
      </span>
      {open &&
        createPortal(
          <div ref={place} className={styles.bubble} aria-hidden="true">
            {note}
          </div>,
          document.body,
        )}
    </>
  );
});
