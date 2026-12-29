import { useCallback, useRef } from 'react';
import { useReducedMotion } from 'motion/react';
import { DURATION, EASING } from '@/lib/animations/fluid-transitions';

export function usePriceDialogHeight() {
    const reducedMotion = useReducedMotion();
    const previousHeight = useRef<number | null>(null);

    return useCallback((body: HTMLDivElement | null) => {
        const dialog = body?.closest<HTMLElement>('[role="dialog"]');
        if (!body || !dialog || reducedMotion) return;

        let animation: Animation | undefined;
        const height = () => dialog.offsetHeight;
        const reset = () => {
            animation?.cancel();
            previousHeight.current = height();
        };
        const resize = () => {
            // 先记录打断处，再让原有 flex 布局算出受视口限制的目标高度。
            const from = animation?.playState === 'running' ? height() : previousHeight.current;
            animation?.cancel();
            const to = height();
            previousHeight.current = to;
            if (from === null || from === to) return;

            // ::details-content 自己在过渡时直接跟随，避免逐帧重启外层动画。
            for (const section of body.querySelectorAll('.price-disclosure')) {
                const opacity = Number(getComputedStyle(section, '::details-content').opacity);
                if (opacity > 0 && opacity < 1) return;
            }
            animation = dialog.animate({ height: [`${from}px`, `${to}px`] }, {
                duration: DURATION.panel * 1000,
                easing: `cubic-bezier(${EASING.easeOutExpo})`,
            });
        };

        // 只观察滚动区内的正文，避免弹框自身的动画反复触发测量。
        const observer = new ResizeObserver(resize);
        observer.observe(body);
        window.addEventListener('resize', reset);
        return () => {
            window.removeEventListener('resize', reset);
            observer.disconnect();
            if (animation?.playState === 'running') previousHeight.current = height();
            animation?.cancel();
        };
    }, [reducedMotion]);
}
