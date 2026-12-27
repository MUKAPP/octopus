import { useSyncExternalStore } from 'react';
import * as Dialog from '@radix-ui/react-dialog';
import { X } from 'lucide-react';
import { useTranslations } from 'use-intl';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';
import { ExtensionErrorBoundary } from './boundary';
import { subscribeExtensionDialogs, getExtensionDialogs } from './dialog-store';
import { FloatingLayerContext } from '@/components/ui/floating-layer';

/** 置于宿主 Provider 内的 Portal，保留主题、语言与查询上下文以及 Radix 焦点管理。 */
export function ExtensionDialogHost() {
    const dialogs = useSyncExternalStore(subscribeExtensionDialogs, getExtensionDialogs);
    const t = useTranslations('extensions');
    return dialogs.map((request, index) => (
        <FloatingLayerContext key={request.id} value={1002 + index * 10}>
        <Dialog.Root open onOpenChange={(open) => { if (!open) request.close(); }}>
            <Dialog.Portal>
                <Dialog.Overlay style={{ zIndex: 1000 + index * 10 }} className="fixed inset-0 bg-white/40 backdrop-blur-xs dark:bg-black/40" />
                <Dialog.Content
                    data-octopus-extension={request.extensionId}
                    data-octopus-id="extension.dialog"
                    aria-describedby={request.description ? `extension-dialog-description-${request.id}` : undefined}
                    onCloseAutoFocus={(event) => {
                        event.preventDefault();
                        if (request.trigger?.isConnected) request.trigger.focus({ preventScroll: true });
                    }}
                    style={{ zIndex: 1001 + index * 10 }}
                    className={cn('scrollbar fixed left-1/2 top-1/2 max-h-(--overlay-height) w-[calc(100%-2rem)] max-w-lg -translate-x-1/2 -translate-y-1/2 overflow-y-auto rounded-3xl border bg-card p-6 text-card-foreground shadow-xl', request.className)}
                >
                    <Dialog.Title className="pr-9 text-lg font-semibold">{request.title}</Dialog.Title>
                    {request.description && <Dialog.Description id={`extension-dialog-description-${request.id}`} className="mt-2 text-sm text-muted-foreground">{request.description}</Dialog.Description>}
                    <Dialog.Close asChild>
                        <Button type="button" variant="ghost" size="icon" className="absolute right-3 top-3" aria-label={t('dialogClose')}><X className="size-4" /></Button>
                    </Dialog.Close>
                    <ExtensionErrorBoundary fallback={<p role="alert" className="mt-4 text-sm text-destructive">{t('componentFallback', { owner: request.extensionId })}</p>}>
                        <div className="mt-4">{request.content}</div>
                    </ExtensionErrorBoundary>
                </Dialog.Content>
            </Dialog.Portal>
        </Dialog.Root>
        </FloatingLayerContext>
    ));
}
