import { useSyncExternalStore } from 'react';
import { extensionRegistry } from './registry';

export function useExtensionRevision() {
    return useSyncExternalStore(extensionRegistry.subscribe, extensionRegistry.getRevision);
}
