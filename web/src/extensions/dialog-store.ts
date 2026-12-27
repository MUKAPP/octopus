import type { ReactNode } from 'react';
import { registerOwnedFloatingLayer } from '@/components/ui/floating-layer';

export interface ExtensionDialogOptions {
    title: string;
    description?: string;
    content: ReactNode;
    className?: string;
    onClose?: () => void;
}

interface DialogRequest extends ExtensionDialogOptions {
    id: number;
    extensionId: string;
    close: () => void;
    trigger: HTMLElement | null;
}

let nextId = 0;
let requests: DialogRequest[] = [];
const listeners = new Set<() => void>();
export const subscribeExtensionDialogs = (listener: () => void) => {
    listeners.add(listener);
    return () => { listeners.delete(listener); };
};
export const getExtensionDialogs = () => requests;
const emit = () => { for (const listener of listeners) listener(); };

export function openExtensionDialog(extensionId: string, options: ExtensionDialogOptions): () => void {
    const id = ++nextId;
    const trigger = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    const unregisterOwner = registerOwnedFloatingLayer(trigger);
    const close = () => {
        if (!requests.some((request) => request.id === id)) return;
        requests = requests.filter((request) => request.id !== id);
        unregisterOwner();
        emit();
        options.onClose?.();
    };
    requests = [...requests, {
        ...options, id, extensionId, close,
        trigger,
    }];
    emit();
    return close;
}
