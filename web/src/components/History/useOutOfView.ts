import { useEffect, useRef, useState, type RefObject } from 'react';
import { useScrolled } from '../Shell/useSidebar';

/** How far under the top of the window the floating header reaches. */
const HEADER_PX = 72;
/** Without IntersectionObserver the strip counts as gone after this much scrolling. */
const FALLBACK_SCROLL_PX = 280;

/**
 * Tells whether the element (a sentinel at the end of the tile strip) has scrolled up out of view,
 * under the header. It uses an IntersectionObserver, and the scroll position where there is none.
 */
export function useOutOfView(): [RefObject<HTMLDivElement | null>, boolean] {
  const ref = useRef<HTMLDivElement>(null);
  const [out, setOut] = useState(false);
  const scrolled = useScrolled(FALLBACK_SCROLL_PX);
  const supported = typeof IntersectionObserver !== 'undefined';
  useEffect(() => {
    const el = ref.current;
    if (!supported || !el) return;
    const observer = new IntersectionObserver(
      ([entry]) => {
        if (entry) setOut(!entry.isIntersecting && entry.boundingClientRect.top < HEADER_PX);
      },
      { rootMargin: `-${HEADER_PX}px 0px 0px 0px` },
    );
    observer.observe(el);
    return () => observer.disconnect();
  }, [supported]);
  return [ref, supported ? out : scrolled];
}
