import { useMemo } from 'react';
import { SearchX } from 'lucide-react';
import { useTranslations } from 'use-intl';
import { useModelList } from '@/api/model';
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

    const sortedModels = useMemo(() => {
        if (!models) return [];
        return [...models].sort((a, b) =>
            sortOrder === 'asc' ? a.name.localeCompare(b.name) : b.name.localeCompare(a.name)
        );
    }, [models, sortOrder]);

    const setFilter = useToolbarViewOptionsStore(s => s.setModelFilter);
    const missing = sortedModels.filter(m => m.price_source === 'missing').length;
    const visibleModels = useMemo(() => {
        const term = searchTerm.toLowerCase().trim();
        const byName = !term ? sortedModels : sortedModels.filter((m) => m.name.toLowerCase().includes(term));
        const hasPricing = (model: (typeof byName)[number]) =>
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
            {missing > 0 && <button type="button" className="mb-2 self-start rounded-lg bg-muted px-3 py-1 text-sm" onClick={() => setFilter(filter === 'missing' ? 'all' : 'missing')}>{t('missing')} · {missing}</button>}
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
                renderItem={(model) => <ModelItem model={model} layout={layout} />}
            />
        </div>
    );
}
