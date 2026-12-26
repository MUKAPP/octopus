import { useEffect, useState } from 'react';
import { X } from 'lucide-react';
import { useTranslations } from 'use-intl';
import { Button } from '@/components/ui/button';
import { Badge } from '@/components/ui/badge';
import { extensionRegistry, type TargetRuntimeInfo } from './registry';
import { useExtensionUIRevision } from './use-revision';

interface InspectedInfo {
    targetId: string;
    instanceId?: string;
    slotId?: string;
    meta?: TargetRuntimeInfo;
}

/** 界面检查器：点选页面元素查看最近组件边界 ID、提供者与包装顺序，不读取表单值。 */
export function UITargetInspector() {
    useExtensionUIRevision();
    const t = useTranslations('extensions');
    const active = extensionRegistry.isInspectorActive();
    const [selected, setSelected] = useState<InspectedInfo | null>(null);
    const [hoverRect, setHoverRect] = useState<DOMRect | null>(null);

    useEffect(() => {
        if (!active) return;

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
            const targetId = el.getAttribute('data-octopus-id') ?? '';
            const instanceId = el.getAttribute('data-octopus-instance') ?? undefined;
            const slotId = el.getAttribute('data-octopus-slot') ?? undefined;
            const meta = extensionRegistry.listTargets().find((m) => m.id === targetId);
            setSelected({ targetId: targetId || slotId || 'unknown', instanceId, slotId, meta });
        };

        window.addEventListener('mousemove', onMouseMove, true);
        window.addEventListener('click', onClick, true);
        return () => {
            window.removeEventListener('mousemove', onMouseMove, true);
            window.removeEventListener('click', onClick, true);
            setHoverRect(null);
        };
    }, [active]);

    if (!active) return null;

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
                className="fixed bottom-4 right-4 z-[9991] w-80 max-w-[calc(100vw-2rem)] rounded-2xl border border-border bg-card/95 p-4 text-card-foreground shadow-xl backdrop-blur"
            >
                <div className="mb-2 flex items-center justify-between gap-2">
                    <span className="text-sm font-semibold">{t('inspector.title')}</span>
                    <Button
                        type="button"
                        variant="ghost"
                        size="icon"
                        className="size-7 rounded-lg"
                        onClick={() => {
                            setSelected(null);
                            extensionRegistry.setInspectorActive(false);
                        }}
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
                            <span className="text-muted-foreground">ID: </span>
                            <code className="font-mono font-semibold">{selected.targetId}</code>
                        </div>
                        {selected.instanceId && (
                            <div>
                                <span className="text-muted-foreground">instance: </span>
                                <code className="font-mono">{selected.instanceId}</code>
                            </div>
                        )}
                        {selected.meta && (
                            <>
                                <div className="flex flex-wrap gap-1">
                                    <Badge variant="outline" className="text-[10px]">{selected.meta.type}</Badge>
                                    <Badge variant="outline" className="text-[10px]">props v{selected.meta.propsVersion}</Badge>
                                    {selected.meta.replacedBy && (
                                        <Badge variant="secondary" className="text-[10px]">
                                            replaced: {selected.meta.replacedBy}
                                        </Badge>
                                    )}
                                    {selected.meta.hiddenBy && (
                                        <Badge variant="destructive" className="text-[10px]">
                                            hidden: {selected.meta.hiddenBy}
                                        </Badge>
                                    )}
                                </div>
                                {selected.meta.wrappedBy.length > 0 && (
                                    <div className="text-muted-foreground">
                                        wrappers: <span className="font-mono text-foreground">{selected.meta.wrappedBy.join(' -> ')}</span>
                                    </div>
                                )}
                                <div className="text-muted-foreground">
                                    ops: <span className="font-mono text-foreground">{selected.meta.allowedOps.join(', ')}</span>
                                </div>
                            </>
                        )}
                    </div>
                )}
            </aside>
        </>
    );
}
