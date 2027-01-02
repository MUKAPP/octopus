import { Batch } from './Batch';
import { ExtensionRegion } from '@/extensions/boundary';
import { useMemo, useState, useSyncExternalStore } from 'react';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';
import { ArrowDown, ArrowUp, ArrowUpDown, ListChecks, SearchX, X } from 'lucide-react';
import { useTranslations } from 'use-intl';
import { useModelList, rateKeys, type RateKey } from '@/api/model';
import { ModelItem } from './Item';
import { useSearchStore } from '@/components/modules/toolbar/search-store';
import { useToolbarViewOptionsStore } from '@/components/modules/toolbar/view-options-store';
import { PageContent } from '@/components/common/PageContent';
import { VirtualizedGrid } from '@/components/common/VirtualizedGrid';
import { ListRequestError } from '@/components/common/ListRequestError';
import { useTabAutoScroll } from '@/hooks/use-tab-auto-scroll';

// 与 lg 断点一致。只挂载可见的单价区域，避免一个插件在响应式的两套布局上同时运行。
const widePriceList = window.matchMedia('(min-width: 64rem)');
function subscribeWidePriceList(notify: () => void) {
    widePriceList.addEventListener('change', notify);
    return () => widePriceList.removeEventListener('change', notify);
}

export function Model() {
    const { data: models, isLoading, isError, isFetching, refetch } = useModelList();
    const commonT = useTranslations('common');
    const t = useTranslations('model');
    const pageKey = 'model' as const;
    const searchTerm = useSearchStore((s) => s.getSearchTerm(pageKey));
    const layout = useToolbarViewOptionsStore((s) => s.getLayout(pageKey));
    const wide = useSyncExternalStore(subscribeWidePriceList, () => widePriceList.matches);
    const sortOrder = useToolbarViewOptionsStore((s) => s.getSortOrder(pageKey));
    const filter = useToolbarViewOptionsStore((s) => s.modelFilter);
    const filterListRef = useTabAutoScroll(filter);

    const [selection, setSelection] = useState<Set<string> | null>(null);
    const [sort, setSort] = useState<{ key: RateKey; direction: number } | null>(null);
    const close = () => setSelection(null);
    const toggle = (name: string) => setSelection(current => {
        if (!current) return null;
        const next = new Set(current);
        if (!next.delete(name)) next.add(name);
        return next;
    });
    const sortedModels = useMemo(() => {
        if (!models) return [];
        if (sort && layout === 'list') return [...models].sort((a, b) =>
            ((a.active ?? a)[sort.key] - (b.active ?? b)[sort.key]) * sort.direction || a.name.localeCompare(b.name));
        return [...models].sort((a, b) =>
            sortOrder === 'asc' ? a.name.localeCompare(b.name) : b.name.localeCompare(a.name)
        );
    }, [models, sortOrder, sort, layout]);

    const setFilter = useToolbarViewOptionsStore(s => s.setModelFilter);
    const filters = useTranslations('toolbar.popover.filter.model');
    const setSearch = useSearchStore(s => s.setSearchTerm);
    const groups = useMemo(() => {
        const term = searchTerm.toLowerCase().trim();
        const byName = !term ? sortedModels : sortedModels.filter((m) => m.name.toLowerCase().includes(term));
        const hasPricing = (model: (typeof byName)[number]) =>
            (model.rules?.write_5m ?? 0) > 0 || (model.rules?.write_1h ?? 0) > 0 ||
            model.rules?.channels?.some(row => rateKeys.some(k => row[k] > 0)) ||
            model.rules?.tiers?.some(row => rateKeys.some(k => row[k] > 0)) ||
            model.input + model.output + model.cache_read + model.cache_write > 0 ||
            model.price_schedule?.rules.some(rule => rule.multiplier === undefined && rule.input + rule.output + rule.cache_read + rule.cache_write > 0) === true;

        return {
            all: byName,
            auto: byName.filter(m => m.price_source === 'auto'),
            manual: byName.filter(m => (m.price_source ?? 'manual') === 'manual'),
            free: byName.filter(m => m.price_source === 'free'),
            missing: byName.filter(m => m.price_source === 'missing'),
            scheduled: byName.filter(m => m.price_schedule?.rules.length),
            priced: byName.filter(hasPricing),
        };
    }, [sortedModels, searchTerm]);
    const visibleModels = groups[filter];
    const selected = useMemo(() => selection ? visibleModels.filter(row => selection.has(row.name)) : [],
        [visibleModels, selection]);

    return (
        <PageContent isLoading={isLoading}>
            {isError && models !== undefined && (
                <ListRequestError
                    description={commonT('listRequestError')}
                    retryLabel={commonT('listRetry')}
                    variant="banner"
                    onRetry={refetch}
                    isRetrying={isFetching}
                />
            )}
            <div className="mb-3 flex flex-wrap items-center gap-1.5 sm:flex-nowrap sm:justify-between sm:gap-2">
                <div ref={filterListRef} className="contents sm:flex sm:min-w-0 sm:flex-nowrap sm:items-center sm:gap-1 sm:tab-scroll">
                    {(['all', 'auto', 'manual', 'free', 'missing', 'scheduled', 'priced'] as const).map(key => (
                        <button key={key} type="button" aria-pressed={filter === key}
                            onClick={() => setFilter(key === filter ? 'all' : key)}
                            className={cn('pressable inline-flex min-h-9 shrink-0 items-center justify-center gap-1 whitespace-nowrap rounded-xl px-1.5 text-xs sm:px-2 sm:text-sm font-medium focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring',
                                filter === key ? 'bg-primary text-primary-foreground' : 'text-muted-foreground hover:bg-foreground/[0.06] hover:text-foreground dark:hover:bg-muted',
                                key === 'missing' && groups.missing.length > 0 && filter !== key && 'text-amber-700 dark:text-amber-400')}>
                            {filters(key)}<span className="rounded-md bg-foreground/10 px-1.5 text-xs tabular-nums">{groups[key].length}</span>
                        </button>
                    ))}
                </div>
                <Button
                    variant="outline"
                    className={cn(
                        'shrink-0 bg-card text-foreground shadow-xs hover:text-foreground max-sm:gap-1 max-sm:px-2 max-sm:text-xs',
                        selection
                            ? 'border-border hover:bg-foreground/[0.06] dark:bg-muted/80 dark:hover:bg-muted'
                            : 'hover:bg-foreground/[0.05] dark:hover:bg-muted',
                    )}
                    onClick={() => setSelection(selection ? null : new Set())}
                >
                    {selection ? <X /> : <ListChecks />}{selection ? t('overlay.cancel') : t('batch')}
                </Button>
            </div>
            {selection && <Batch models={sortedModels} selected={selected} visibleCount={visibleModels.length} close={close}
                selectAll={() => setSelection(new Set(selected.length === visibleModels.length ? [] : visibleModels.map(row => row.name)))} />}
            <p className="mb-2 px-1 text-xs text-muted-foreground">{t('create.priceHint')}</p>
            {layout === 'list' && <div className={cn('mb-2 hidden grid-cols-[minmax(0,1fr)_repeat(4,15%)] rounded-xl bg-muted/60 py-1 text-xs text-muted-foreground lg:grid', selection ? 'pl-[97px] pr-[17px]' : 'pl-[69px] pr-[105px]')}>
                <button type="button" className="pressable text-left hover:text-foreground focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring rounded-md" onClick={() => setSort(null)}>{t('create.name')}</button>
                {rateKeys.map((key, i) => {
                    const Icon = sort?.key !== key ? ArrowUpDown : sort.direction === 1 ? ArrowUp : ArrowDown;
                    return <button key={key} type="button" className={cn('pressable flex min-h-8 items-center justify-end gap-1 rounded-md hover:text-foreground focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring', sort?.key === key && 'font-semibold text-primary')}
                        onClick={() => setSort({ key, direction: sort?.key === key ? -sort.direction : 1 })}>
                        {t('overlay.' + ['input', 'output', 'cacheRead', 'cacheWrite'][i])}<Icon className="size-3" />
                    </button>;
                })}
            </div>}
            <VirtualizedGrid
                items={visibleModels}
                layout={layout}
                columns={{ default: 1, md: 2, lg: 3 }}
                estimateItemHeight={layout === 'list' ? 84 : 172}
                emptyState={
                    isError && models === undefined ? (
                        <ListRequestError
                            description={commonT('listRequestError')}
                            retryLabel={commonT('listRetry')}
                            onRetry={refetch}
                            isRetrying={isFetching}
                        />
                    ) : (
                        <div className="flex flex-col items-center gap-3 text-center text-muted-foreground">
                            <SearchX className="size-10 opacity-40" aria-hidden="true" />
                            <p className="text-sm">{models?.length ? t('noResults') : t('empty')}</p>
                            {!!models?.length && <Button className="rounded-xl" variant="outline" onClick={() => { setFilter('all'); setSearch(pageKey, ''); }}>{t('resetFilters')}</Button>}
                        </div>
                    )
                }
                getItemKey={(model) => `model-${model.name}`}
                renderItem={(model) => (
                    <ExtensionRegion id="core.model.row" instanceId={model.name} context={{ model, active: model.active ?? model, layout }}>
                        <ModelItem model={model} models={sortedModels} layout={layout} wide={wide} selected={selection?.has(model.name)}
                            toggle={selection ? () => toggle(model.name) : undefined} />
                    </ExtensionRegion>
                )}
            />
        </PageContent>
    );
}
