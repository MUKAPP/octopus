import { Batch } from './Batch';
import { useMemo, useState } from 'react';
import { SearchX } from 'lucide-react';
import { useTranslations } from 'use-intl';
import { useModelList, rateKeys, type RateKey } from '@/api/model';
import { ModelItem } from './Item';
import { useSearchStore, useToolbarViewOptionsStore } from '@/components/modules/toolbar';
import { VirtualizedGrid } from '@/components/common/VirtualizedGrid';
import { ListRequestError } from '@/components/common/ListRequestError';

export function Model() {
    const { data: models, isLoading, isError, isFetching, refetch } = useModelList();
    const commonT = useTranslations('common');
    const t = useTranslations('model');
    const pageKey = 'model' as const;
    const searchTerm = useSearchStore((s) => s.getSearchTerm(pageKey));
    const layout = useToolbarViewOptionsStore((s) => s.getLayout(pageKey));
    const sortOrder = useToolbarViewOptionsStore((s) => s.getSortOrder(pageKey));
    const filter = useToolbarViewOptionsStore((s) => s.modelFilter);

    const [selection, setSelection] = useState<string[] | null>(null);
    const [sort, setSort] = useState<{ key: RateKey; direction: number } | null>(null);
    const close = () => setSelection(null);
    const sortedModels = useMemo(() => {
        if (!models) return [];
        if (sort && layout === 'list') return [...models].sort((a, b) =>
            ((a.active ?? a)[sort.key] - (b.active ?? b)[sort.key]) * sort.direction || a.name.localeCompare(b.name));
        return [...models].sort((a, b) =>
            sortOrder === 'asc' ? a.name.localeCompare(b.name) : b.name.localeCompare(a.name)
        );
    }, [models, sortOrder, sort, layout]);

    const setFilter = useToolbarViewOptionsStore(s => s.setModelFilter);
    const missing = sortedModels.filter(m => m.price_source === 'missing').length;
    const visibleModels = useMemo(() => {
        const term = searchTerm.toLowerCase().trim();
        const byName = !term ? sortedModels : sortedModels.filter((m) => m.name.toLowerCase().includes(term));
        const hasPricing = (model: (typeof byName)[number]) =>
            (model.rules?.write_5m ?? 0) > 0 || (model.rules?.write_1h ?? 0) > 0 ||
            model.rules?.channels?.some(row => rateKeys.some(k => row[k] > 0)) ||
            model.rules?.tiers?.some(row => rateKeys.some(k => row[k] > 0)) ||
            model.input + model.output + model.cache_read + model.cache_write > 0 ||
            model.price_schedule?.rules.some(rule => rule.multiplier === undefined && rule.input + rule.output + rule.cache_read + rule.cache_write > 0) === true;

        if (filter === 'priced') {
            return byName.filter(hasPricing);
        }
        if (filter === 'scheduled') return byName.filter(m => m.price_schedule?.rules.length);
        if (filter !== 'all') return byName.filter(m => m.price_source === filter);

        return byName;
    }, [sortedModels, searchTerm, filter]);

    return (
        <div className="relative flex flex-1 flex-col">
            {isError && models !== undefined && (
                <ListRequestError
                    description={commonT('listRequestError')}
                    retryLabel={commonT('listRetry')}
                    variant="banner"
                    onRetry={refetch}
                    isRetrying={isFetching}
                />
            )}
            <div className="flex items-center gap-2">
                <button type="button" className="mb-2 rounded-lg bg-muted px-3 py-1 text-sm" onClick={() => setSelection(selection ? null : [])}>{selection ? t('overlay.cancel') : t('batch')}</button>
                {missing > 0 && <button type="button" className="mb-2 self-start rounded-lg bg-muted px-3 py-1 text-sm" onClick={() => setFilter(filter === 'missing' ? 'all' : 'missing')}>{t('missing')} · {missing}</button>}
            </div>
            {selection && <Batch models={sortedModels} selected={visibleModels.filter(row => selection.includes(row.name))} close={close}
                selectAll={() => setSelection(visibleModels.every(row => selection.includes(row.name)) ? [] : visibleModels.map(row => row.name))} />}
            {layout === 'list' && <div className={'mb-2 hidden grid-cols-[minmax(0,1fr)_repeat(4,12%)] pr-[108px] text-xs text-muted-foreground lg:grid ' + (selection ? 'pl-[108px]' : 'pl-20')}>
                <button className="text-left" onClick={() => setSort(null)}>{t('create.name')}</button>
                {rateKeys.map((key, i) => <button key={key} className="text-right" onClick={() => setSort({ key, direction: sort?.key === key ? -sort.direction : 1 })}>
                    {t('overlay.' + ['input', 'output', 'cacheRead', 'cacheWrite'][i])}{sort?.key === key && (sort.direction === 1 ? ' ↑' : ' ↓')}
                </button>)}
            </div>}
            <VirtualizedGrid
                items={visibleModels}
                isLoading={isLoading}
                layout={layout}
                columns={{ default: 1, md: 2, lg: 3 }}
                estimateItemHeight={112}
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
                        </div>
                    )
                }
                getItemKey={(model) => `model-${model.name}`}
                renderItem={(model) => <ModelItem model={model} layout={layout} selected={selection?.includes(model.name)}
                    toggle={selection ? () => setSelection(selection.includes(model.name) ? selection.filter(n => n !== model.name) : [...selection, model.name]) : undefined} />}
            />
        </div>
    );
}
