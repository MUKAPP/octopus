import { useId } from 'react';
import { useReducedMotion } from 'motion/react';
import { SPRING } from '@/lib/animations/fluid-transitions';

/** 形变两端共用实例 ID，只在交互状态变化时重新测量，避免虚拟行重排触发位移动画。 */
export function useSharedMorph(layoutDependency: boolean | number, enabled = true) {
    const id = useId();
    const shouldReduceMotion = useReducedMotion();
    return {
        layoutId: enabled && !shouldReduceMotion ? id : undefined,
        layoutDependency,
        transition: SPRING.morph,
    };
}
