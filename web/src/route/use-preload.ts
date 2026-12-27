import { useCallback } from 'react';
import { CONTENT_MAP } from './config';
import { extensionRegistry } from '@/extensions/registry';

export function usePreload() {
    const preload = useCallback((routeId: string) => {
        if (extensionRegistry.getShellContentMode() === 'custom') return;
        const component = CONTENT_MAP[routeId];
        if (component?.preload) {
            void component.preload().catch(() => undefined);
        }
    }, []);

    return { preload };
}
