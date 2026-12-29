import { createContext, useCallback, useContext, useRef, type Ref } from 'react';
import { useMergeRefs } from '@floating-ui/react';

/** Portal 仍挂在 body，层级通过 React 上下文继承，不改变宿主默认浮层行为。 */
export const FloatingLayerContext = createContext<number | undefined>(undefined);
export const useFloatingLayerIndex = () => useContext(FloatingLayerContext);

/** 退出途中重开时 Radix 复用内容节点，不再触发挂载时的自动聚焦。 */
export function useLayerTransition(ref: Ref<HTMLDivElement> | undefined, focusSelector: string) {
    const setRef = useMergeRefs([ref]);
    const triggerRef = useRef<HTMLElement | null>(null);
    const contentRef = useCallback((node: HTMLDivElement | null) => {
        if (!node) return;
        setRef?.(node);

        // 关闭时 Radix 会移除 aria-controls，在挂载时记下本层的触发器。
        const trigger = document.querySelector<HTMLElement>(`[aria-controls="${CSS.escape(node.id)}"]`);
        triggerRef.current = trigger;
        const isSelect = node.dataset.slot === 'select-content';
        // Select 在整个退出期间仍锁住 body，只放行该菜单自己的触发器。
        if (isSelect) trigger?.setAttribute('data-menu-mounted', '');

        const onReverse = (event: AnimationEvent) => {
            if (event.target !== node || event.animationName !== 'radix-exit' || node.dataset.state !== 'open') return;
            if (node.contains(document.activeElement)) return;
            const target = node.querySelector<HTMLElement>(focusSelector) ?? node;
            target.focus({ preventScroll: true });
        };
        node.addEventListener('animationcancel', onReverse);
        // Select 切换到离屏 Fragment 时会更换子节点，必须直接返回此次挂载的清理函数。
        return () => {
            node.removeEventListener('animationcancel', onReverse);
            if (isSelect) trigger?.removeAttribute('data-menu-mounted');
            triggerRef.current = null;
            setRef?.(null);
        };
    }, [focusSelector, setRef]);
    return { contentRef, triggerRef };
}

const ownedLayers = new WeakMap<HTMLElement, Set<object>>();

/** 从当前触发器明确关联父弹窗；同步登记以覆盖子 Portal 挂载前后的输入事件。 */
export function registerOwnedFloatingLayer(trigger: HTMLElement | null): () => void {
    const owner = trigger?.closest<HTMLElement>('[role="dialog"]');
    if (!owner) return () => {};
    const token = {};
    const layers = ownedLayers.get(owner) ?? new Set<object>();
    layers.add(token);
    ownedLayers.set(owner, layers);
    return () => {
        layers.delete(token);
        if (layers.size === 0) ownedLayers.delete(owner);
    };
}

export function hasOwnedFloatingLayer(owner: HTMLElement | null): boolean {
    return owner !== null && (ownedLayers.get(owner)?.size ?? 0) > 0;
}
