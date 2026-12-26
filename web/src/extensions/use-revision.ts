import { useSyncExternalStore } from 'react';
import { extensionRegistry } from './registry';

export function useExtensionRevision() {
    return useSyncExternalStore(extensionRegistry.subscribe, extensionRegistry.getRevision);
}

export function useExtensionUIRevision() {
    return useSyncExternalStore(extensionRegistry.subscribeUI, extensionRegistry.getUIRevision);
}
