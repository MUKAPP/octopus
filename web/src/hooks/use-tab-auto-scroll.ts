import { useLayoutEffect, useRef } from 'react';
import { useReducedMotion } from 'motion/react';

/** 只横移当前标签栏，避免 scrollIntoView 连带滚动页面或弹窗。 */
export function useTabAutoScroll<T extends HTMLElement = HTMLDivElement>(activeValue: string | number | null) {
    const listRef = useRef<T>(null);
    const initialized = useRef(false);
    const reduceMotion = useReducedMotion();

    useLayoutEffect(() => {
        const list = listRef.current;
        const tab = list?.querySelector<HTMLElement>('[aria-selected="true"], [aria-pressed="true"], [aria-current="page"]');
        if (!list || !tab) return;

        const reveal = () => {
            const first = !initialized.current;
            initialized.current = true;
            if (!list.clientWidth || list.scrollWidth <= list.clientWidth) return;
            const bounds = list.getBoundingClientRect();
            const item = tab.getBoundingClientRect();
            const margin = Math.min(item.width, bounds.width / 4);
            if (item.left - bounds.left >= margin && bounds.right - item.right >= margin) return;

            list.scrollBy({
                left: item.left - bounds.left + (item.width - bounds.width) / 2,
                behavior: first || reduceMotion || tab.matches(':focus-visible') ? 'instant' : 'smooth',
            });
        };

        // 首次观测、切换选项和尺寸变化时定位；手动横滑时不拉回选中项。
        const observer = new ResizeObserver(reveal);
        observer.observe(list);
        for (const item of list.children) observer.observe(item);
        tab.addEventListener('click', reveal);
        return () => {
            observer.disconnect();
            tab.removeEventListener('click', reveal);
        };
    }, [activeValue, reduceMotion]);

    return listRef;
}
