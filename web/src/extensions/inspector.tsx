import { useEffect, useState, useSyncExternalStore } from 'react';
import { X } from 'lucide-react';
import { useTranslations } from 'use-intl';
import { Button } from '@/components/ui/button';
import { Badge } from '@/components/ui/badge';
import { extensionRegistry, type TargetRuntimeInfo } from './registry';
import { useExtensionRevision } from './use-revision';

interface InspectedInfo {
    targetId: string;
    instanceId?: string;
    slotId?: string;
}

function MetadataView({ meta }: { meta: TargetRuntimeInfo }) {
    const t = useTranslations('extensions.inspector');
    return (
        <div className="space-y-2 border-t border-border pt-2">
            <code className="block break-all font-mono font-semibold">{meta.id}</code>
            <div className="flex flex-wrap gap-1">
                <Badge variant="outline" className="text-[10px]">{t(`types.${meta.type}`)}</Badge>
                <Badge variant="outline" className="text-[10px]">{t('propsVersion', { version: meta.propsVersion })}</Badge>
                {meta.hiddenBy && <Badge variant="destructive" className="text-[10px]">{t('hidden')}: {meta.hiddenBy}</Badge>}
            </div>
            <div>{t('provider')}: <code>{meta.currentProvider === 'core' ? t('builtin') : meta.currentProvider}</code></div>
            <div className="text-muted-foreground">{t('defaultProvider')}: {t('builtin')} · {t('fallbackProvider')}: {t('builtin')}</div>
            {meta.wrappedBy.length > 0 && <div>{t('wrappers')}: <code>{meta.wrappedBy.join(' → ')}</code></div>}
            {meta.modifiedBy.length > 0 && <div>{t('modifiers')}: <code>{meta.modifiedBy.join(' → ')}</code></div>}
            {meta.contributors.length > 0 && <div>{t('contributors')}: <ul className="mt-1 space-y-1">{meta.contributors.map((item) => (
                <li key={`${item.extensionId}:${item.id}`} className="break-all font-mono">{item.extensionId}@{item.extensionVersion} · {item.id} · {t('priority')}: {item.priority}</li>
            ))}</ul></div>}
            <div>{t('operations')}: <code>{meta.allowedOps.join(', ')}</code></div>
            <div>{t('propsSchema')}: {Object.keys(meta.propsSchema).length === 0 ? t('emptyProps') : (
                <dl className="mt-1 space-y-1 font-mono">{Object.entries(meta.propsSchema).map(([key, type]) => <div key={key}><dt>{key}</dt><dd className="break-words pl-2 text-muted-foreground">{type}</dd></div>)}</dl>
            )}</div>
        </div>
    );
}

/** 界面检查器：点选页面元素查看最近组件边界 ID、提供者与包装顺序，不读取表单值。 */
export function UITargetInspector() {
    const t = useTranslations('extensions');
    const active = useSyncExternalStore(extensionRegistry.subscribeUI, extensionRegistry.isInspectorActive);
    useExtensionRevision();
    const [selected, setSelected] = useState<InspectedInfo | null>(null);
    const [hoverRect, setHoverRect] = useState<DOMRect | null>(null);

    useEffect(() => {
        if (!active) return;

        const onKeyDown = (event: KeyboardEvent) => {
            if (event.key !== 'Escape' || event.isComposing || event.defaultPrevented) return;
            event.preventDefault();
            event.stopPropagation();
            extensionRegistry.setInspectorActive(false);
        };

        const onMouseMove = (event: MouseEvent) => {
            const el = event.target instanceof Element ? event.target.closest('[data-octopus-id],[data-octopus-slot]') : null;
            if (!el || el.closest('[data-octopus-inspector="true"]')) {
                setHoverRect(null);
                return;
            }
            setHoverRect(el.getBoundingClientRect());
        };

        const onClick = (event: MouseEvent) => {
            const target = event.target instanceof Element ? event.target : null;
            if (!target || target.closest('[data-octopus-inspector="true"]')) return;
            const el = target.closest('[data-octopus-id],[data-octopus-slot]');
            if (!el) return;
            event.preventDefault();
            event.stopPropagation();
            const component = target.closest('[data-octopus-id]');
            const slot = target.closest('[data-octopus-slot]');
            const targetId = component?.getAttribute('data-octopus-id') ?? '';
            const instanceId = component?.getAttribute('data-octopus-instance') ?? undefined;
            const slotId = slot?.getAttribute('data-octopus-slot') ?? undefined;
            setSelected({ targetId: targetId || slotId || '', instanceId, slotId });
        };

        window.addEventListener('keydown', onKeyDown, true);
        window.addEventListener('mousemove', onMouseMove, true);
        window.addEventListener('click', onClick, true);
        return () => {
            window.removeEventListener('keydown', onKeyDown, true);
            window.removeEventListener('mousemove', onMouseMove, true);
            window.removeEventListener('click', onClick, true);
            setSelected(null);
            setHoverRect(null);
        };
    }, [active]);

    if (!active) return null;
    const selectedMetadata = extensionRegistry.listTargets().filter((meta) => meta.id === selected?.targetId || meta.id === selected?.slotId);

    return (
        <>
            {hoverRect && (
                <div
                    aria-hidden="true"
                    className="pointer-events-none fixed z-[9990] rounded-lg border-2 border-primary bg-primary/10 transition-all duration-75"
                    style={{
                        top: hoverRect.top,
                        left: hoverRect.left,
                        width: hoverRect.width,
                        height: hoverRect.height,
                    }}
                />
            )}
            <aside
                data-octopus-inspector="true"
                className="scrollbar fixed bottom-4 right-4 z-[9991] max-h-[70dvh] w-80 max-w-[calc(100vw-2rem)] overflow-y-auto rounded-2xl border border-border bg-card/95 p-4 text-card-foreground shadow-xl backdrop-blur"
            >
                <div className="mb-2 flex items-center justify-between gap-2">
                    <span className="text-sm font-semibold">{t('inspector.title')}</span>
                    <Button
                        type="button"
                        variant="ghost"
                        size="icon"
                        className="size-7 rounded-lg"
                        onClick={() => extensionRegistry.setInspectorActive(false)}
                        aria-label={t('inspector.close')}
                    >
                        <X className="size-4" />
                    </Button>
                </div>
                {!selected ? (
                    <p className="text-xs text-muted-foreground">{t('inspector.hint')}</p>
                ) : (
                    <div className="space-y-2 text-xs">
                        <div>
                            <span className="text-muted-foreground">{t('inspector.target')}: </span>
                            <code className="font-mono font-semibold">{selected.targetId}</code>
                        </div>
                        {selected.instanceId && (
                            <div>
                                <span className="text-muted-foreground">{t('inspector.instance')}: </span>
                                <code className="font-mono">{selected.instanceId}</code>
                            </div>
                        )}
                        {selectedMetadata.map((meta) => <MetadataView key={meta.id} meta={meta} />)}
                    </div>
                )}
            </aside>
        </>
    );
}
