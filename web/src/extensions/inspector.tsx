import { useCallback, useEffect, useMemo, useState, useSyncExternalStore } from 'react';
import { ChevronDown, ChevronRight, ChevronUp, Crosshair, Puzzle, Search, X } from 'lucide-react';
import { useTranslations } from 'use-intl';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { cn } from '@/lib/utils';
import { extensionRegistry, type TargetRuntimeInfo } from './registry';
import { useExtensionRevision } from './use-revision';
import { TargetDetails } from './target-details';
import { TargetPicker, type TargetHit } from './target-picker';

function extensionsFor(meta: TargetRuntimeInfo) {
    return [meta.replacedBy, meta.hiddenBy, meta.disabledBy, ...meta.wrappedBy, ...meta.modifiedBy,
        ...meta.decoratedBy, ...meta.contributors.map(item => item.extensionId)].filter(Boolean);
}

function InspectorPanel() {
    'use no memo'; // 与注册表的修订号同步，不缓存外部状态读取。
    const t = useTranslations('extensions.inspector');
    const nav = useTranslations('navbar');
    const revision = useExtensionRevision();
    const targets = useMemo(() => {
        void revision;
        return extensionRegistry.listTargets();
    }, [revision]);
    const [query, setQuery] = useState('');
    const [filter, setFilter] = useState<'all' | 'slots' | 'affected'>('all');
    const [path, setPath] = useState<TargetHit[]>([]);
    const [index, setIndex] = useState(0);
    const [collapsed, setCollapsed] = useState(false);
    const [picking, setPicking] = useState(false);
    const select = useCallback((hits: TargetHit[]) => {
        setPath(hits);
        setIndex(0);
        setPicking(false);
        setCollapsed(false);
    }, []);

    useEffect(() => {
        const onKeyDown = (event: KeyboardEvent) => {
            if (event.key !== 'Escape' || event.isComposing || event.defaultPrevented) return;
            if (!picking && event.target instanceof Element && event.target.closest('[role="dialog"],[role="alertdialog"],[role="listbox"]')) return;
            event.preventDefault();
            event.stopPropagation();
            if (picking) setPicking(false);
            else extensionRegistry.setInspectorActive(false);
        };
        window.addEventListener('keydown', onKeyDown, true);
        return () => window.removeEventListener('keydown', onKeyDown, true);
    }, [picking]);

    function label(id: string) {
        if (id.startsWith('core.page.')) {
            const route = id.slice('core.page.'.length);
            if (nav.has(route)) return nav(route);
        }
        const key = 'targets.' + id.replaceAll('.', '_');
        return t.has(key) ? t(key) : id;
    }

    const term = query.trim().toLowerCase();
    const results = targets.filter(meta => {
        if (filter === 'slots' && meta.type !== 'slot') return false;
        const owners = extensionsFor(meta);
        if (filter === 'affected' && !owners.length) return false;
        return !term || [meta.id, label(meta.id), ...owners].join(' ').toLowerCase().includes(term);
    });

    return (
        <aside data-octopus-inspector="true" aria-label={t('title')}
            className={cn('pointer-events-auto fixed right-(--overlay-right) bottom-(--nav-clearance) z-[9991] flex max-h-[min(65dvh,calc(100dvh-var(--nav-clearance)-var(--overlay-top)))] max-w-(--overlay-width) flex-col rounded-2xl border bg-card text-card-foreground shadow-xl md:bottom-(--overlay-bottom) md:max-h-[min(78dvh,var(--overlay-height))]',
                !collapsed && !picking && 'w-96')}>
            <div className="flex shrink-0 items-center gap-1 px-2 py-2">
                {picking ? (
                    <>
                        <Crosshair className="mx-1.5 size-4 shrink-0 text-primary" />
                        <TargetPicker onPick={select} />
                        <Button type="button" size="sm" variant="secondary" className="ml-2 text-xs" onClick={() => setPicking(false)}>{t('cancel')}</Button>
                    </>
                ) : (
                    <>
                        {!collapsed && <h2 className="mr-auto min-w-0 truncate pl-2 text-sm font-semibold">{t('title')}</h2>}
                        <Button type="button" size="sm" className="text-xs" onClick={() => setPicking(true)}>
                            <Crosshair className="size-3.5" />{t('pick')}
                        </Button>
                        <Button type="button" size="icon-sm" variant="ghost" aria-expanded={!collapsed}
                            title={t(collapsed ? 'expand' : 'collapse')} aria-label={t(collapsed ? 'expand' : 'collapse')}
                            onClick={() => setCollapsed(!collapsed)}>
                            {collapsed ? <ChevronUp /> : <ChevronDown />}
                        </Button>
                        <Button type="button" size="icon-sm" variant="ghost" aria-label={t('close')} title={t('close')}
                            onClick={() => extensionRegistry.setInspectorActive(false)}><X /></Button>
                    </>
                )}
            </div>
            {!picking && !collapsed && (path.length ? (
                <TargetDetails path={path} index={index} targets={targets} label={label} onSelect={setIndex}
                    onSlot={id => select([{ id }, ...path.slice(index)])} onBack={() => select([])} />
            ) : (
                <>
                    <div className="space-y-2 border-b px-3 pb-2">
                        <p className="text-xs leading-relaxed text-muted-foreground">{t('hint')}</p>
                        <div className="relative">
                            <Search className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground" />
                            <Input type="search" className="pl-9" placeholder={t('search')} aria-label={t('search')}
                                value={query} onChange={event => setQuery(event.target.value)} />
                        </div>
                        <div className="flex flex-wrap items-center gap-1">
                            {(['all', 'slots', 'affected'] as const).map(key => (
                                <Button key={key} type="button" variant={filter === key ? 'secondary' : 'ghost'} size="sm"
                                    className="h-7 rounded-lg px-2 text-xs" aria-pressed={filter === key} onClick={() => setFilter(key)}>
                                    {t(key)}
                                </Button>
                            ))}
                            <span role="status" className="ml-auto text-xs text-muted-foreground tabular-nums">{results.length} / {targets.length}</span>
                        </div>
                    </div>
                    <div key={filter + ':' + term} className="scrollbar min-h-0 max-h-80 overflow-y-auto overscroll-contain p-1.5">
                        {!results.length && <p className="p-4 text-center text-xs text-muted-foreground">{t('noResults')}</p>}
                        {results.map(meta => (
                            <button key={meta.id} type="button" onClick={() => select([{ id: meta.id }])}
                                className="action-row flex w-full items-center gap-2 rounded-xl px-2.5 py-2 text-left text-xs hover:bg-muted focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring">
                                <span className="min-w-0 flex-1">
                                    <span className="block font-medium">{label(meta.id)}</span>
                                    <code className="mt-0.5 block break-all text-[11px] text-muted-foreground">{meta.id}</code>
                                </span>
                                {extensionsFor(meta).length > 0 && <Puzzle className="size-3.5 text-primary" aria-label={t('affected')} />}
                                <span className="text-muted-foreground">{t('types.' + meta.type)}</span>
                                <ChevronRight className="size-3.5 text-muted-foreground" />
                            </button>
                        ))}
                    </div>
                </>
            ))}
        </aside>
    );
}

export function UITargetInspector() {
    const active = useSyncExternalStore(extensionRegistry.subscribeUI, extensionRegistry.isInspectorActive);
    return active ? <InspectorPanel /> : null;
}
