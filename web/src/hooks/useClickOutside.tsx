import { RefObject, useEffect } from 'react';
import { getOverlayScrollbarViewport } from '@/lib/overlay-scrollbars';

function useClickOutside<T extends HTMLElement>(
  ref: RefObject<T>,
  handler: (event: PointerEvent) => void,
  shouldIgnore?: (event: PointerEvent) => boolean
): void {
  useEffect(() => {
    const handleClickOutside = (event: PointerEvent) => {
      if (shouldIgnore?.(event)) {
        return;
      }
      if (!ref || !ref.current || ref.current.contains(event.target as Node)) {
        return;
      }
      const scrollbarViewport = getOverlayScrollbarViewport(event.target);
      if (scrollbarViewport && ref.current.contains(scrollbarViewport)) {
        return;
      }

      handler(event);
    };

    // pointerdown 已包含触屏；后续 touchstart 可能发生在子菜单已经关闭之后。
    document.addEventListener('pointerdown', handleClickOutside, true);

    return () => {
      document.removeEventListener('pointerdown', handleClickOutside, true);
    };
  }, [ref, handler, shouldIgnore]);
}

export default useClickOutside;
