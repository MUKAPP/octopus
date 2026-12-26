import { useEffect } from 'react';
import { useQueries } from '@tanstack/react-query';
import {
    apiKeyListQueryOptions,
    channelListQueryOptions,
    modelListQueryOptions,
    statsAPIKeyQueryOptions,
    statsDailyQueryOptions,
    statsHourlyQueryOptions,
    statsTodayQueryOptions,
    statsTotalQueryOptions,
} from '@/api/queries';
import { useLogOverview } from '@/api/endpoints/log';
import { PageContent } from '@/components/common/PageContent';
import { ExtensionBoundary, ExtensionSlot } from '@/extensions';
import { Activity } from './activity';
import { HourlyPulseChart } from './HourlyPulseChart';
import { LiveActivityCard } from './LiveActivityCard';
import { OpsInspectorCard } from './OpsInspectorCard';
import { PulseCards } from './PulseCards';
import { useHomeLiveStore } from './store';

export function BuiltinHourlyChart() {
    return <HourlyPulseChart />;
}

export function BuiltinHomeActivity() {
    return <Activity />;
}

export function Home() {
    // 只等待首屏快照，不等待实时日志流建立连接。
    const isLoading = useQueries({
        queries: [
            statsTodayQueryOptions, statsTotalQueryOptions, statsHourlyQueryOptions, statsDailyQueryOptions,
            channelListQueryOptions, apiKeyListQueryOptions, statsAPIKeyQueryOptions, modelListQueryOptions,
        ],
        combine: (results) => results.some((query) => query.isLoading),
    });
    const { activeLogs, recentLogs, status, refresh } = useLogOverview();
    const setLiveSnapshot = useHomeLiveStore((s) => s.setLiveSnapshot);
    const setRefreshStream = useHomeLiveStore((s) => s.setRefreshStream);
    const resetLiveState = useHomeLiveStore((s) => s.resetLiveState);

    useEffect(() => {
        setLiveSnapshot(status, activeLogs.length);
    }, [status, activeLogs.length, setLiveSnapshot]);

    useEffect(() => {
        setRefreshStream(refresh);
        return () => {
            resetLiveState();
        };
    }, [refresh, setRefreshStream, resetLiveState]);

    return (
        <PageContent isLoading={isLoading} className="space-y-4 md:space-y-5 pb-nav-clearance md:pb-[calc(1rem+var(--safe-area-bottom))]">
            <PulseCards activeCount={activeLogs.length} />
            <ExtensionSlot id="home.cards" className="grid grid-cols-1 gap-4 md:grid-cols-2" />
            <ExtensionBoundary
                id="core.home.hourlyChart"
                defaultComponent={BuiltinHourlyChart}
                componentProps={{}}
                wrapElement
            />
            <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
                <OpsInspectorCard />
                <LiveActivityCard
                    activeLogs={activeLogs}
                    recentLogs={recentLogs}
                    status={status}
                />
            </div>
            <ExtensionBoundary
                id="core.home.activity"
                defaultComponent={BuiltinHomeActivity}
                componentProps={{}}
                wrapElement
            />
        </PageContent>
    );
}
