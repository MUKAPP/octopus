import { useMemo } from 'react';
import { PageContent } from '@/components/common/PageContent';
import { useAnalytics, useAnalyticsDimensions, type AnalyticsFilters } from '@/api/endpoints/analytics';
import { useAnalyticsViewStore } from './store';
import { FilterBar } from './FilterBar';
import { SummaryCards } from './SummaryCards';
import { TrendChart } from './TrendChart';
import { BreakdownTable } from './BreakdownTable';
import { AnalysisDetails } from './AnalysisDetails';
import { ExtensionSlot } from '@/extensions';


export function Analytics() {
    const period = useAnalyticsViewStore((state) => state.period);
    const customStartDate = useAnalyticsViewStore((state) => state.customStartDate);
    const customEndDate = useAnalyticsViewStore((state) => state.customEndDate);
    const model = useAnalyticsViewStore((state) => state.model);
    const actualModel = useAnalyticsViewStore((state) => state.actualModel);
    const apiKey = useAnalyticsViewStore((state) => state.apiKey);
    const channel = useAnalyticsViewStore((state) => state.channel);
    const status = useAnalyticsViewStore((state) => state.status);
    const stream = useAnalyticsViewStore((state) => state.stream);
    const reasoningEffort = useAnalyticsViewStore((state) => state.reasoningEffort);
    const taskType = useAnalyticsViewStore((state) => state.taskType);
    const clientProtocol = useAnalyticsViewStore((state) => state.clientProtocol);
    const errorCategory = useAnalyticsViewStore((state) => state.errorCategory);

    const filters = useMemo<AnalyticsFilters>(() => ({
        period,
        customStartDate,
        customEndDate,
        model,
        actualModel,
        apiKey,
        channel,
        status, stream, reasoningEffort, taskType, clientProtocol, errorCategory,
    }), [period, customStartDate, customEndDate, model, actualModel, apiKey, channel, status, stream, reasoningEffort, taskType, clientProtocol, errorCategory]);

    const analyticsQuery = useAnalytics(filters);
    const dimensionsQuery = useAnalyticsDimensions({ period, customStartDate, customEndDate });

    return (
        <PageContent isLoading={analyticsQuery.isLoading || dimensionsQuery.isLoading} className="space-y-4 pb-nav-clearance md:pb-[calc(1rem+var(--safe-area-bottom))]">
            <FilterBar query={analyticsQuery} dimensionsQuery={dimensionsQuery} />
            <ExtensionSlot id="analytics.dimensions" context={{ filters, analyticsQuery, dimensionsQuery }} />
            <SummaryCards query={analyticsQuery} />
            <TrendChart query={analyticsQuery} />
            <AnalysisDetails query={analyticsQuery} />
            <BreakdownTable query={analyticsQuery} />
        </PageContent>
    );
}
