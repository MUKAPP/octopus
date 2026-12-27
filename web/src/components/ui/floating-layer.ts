import { createContext, useContext } from 'react';

/** Portal 仍挂在 body，层级通过 React 上下文继承，不改变宿主默认浮层行为。 */
export const FloatingLayerContext = createContext<number | undefined>(undefined);
export const useFloatingLayerIndex = () => useContext(FloatingLayerContext);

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
