import { useMemo, useRef, useState } from 'react';
import { useReducedMotion } from 'motion/react';
import { DURATION } from '@/lib/animations/fluid-transitions';
import { useLocale, useTranslations } from 'use-intl';
import { Bar, BarChart, CartesianGrid, XAxis, YAxis } from 'recharts';
import { ChartNoAxesColumn, Gauge, RotateCcw, Timer, Waves } from 'lucide-react';
import type { UseQueryResult } from '@tanstack/react-query';
import type { AnalyticsDistribution, AnalyticsFeatureRow, AnalyticsResponseFormatted, FormattedValue } from '@/api/endpoints/analytics';
import { Tabs, TabsContent, TabsContents, TabsList, TabsTrigger } from '@/components/animate-ui/components/animate/tabs';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { ChartContainer, ChartTooltip, ChartTooltipContent } from '@/components/ui/chart';
import { cn, formatCount, formatMoney, formatMoneyText, formatTime } from '@/lib/utils';

interface Props { query: UseQueryResult<AnalyticsResponseFormatted> }
type View = 'efficiency' | 'performance' | 'reliability' | 'traffic' | 'features';
type Feature = 'stream' | 'reasoning_effort' | 'client_protocol' | 'task_type';
const VIEWS: View[] = ['efficiency', 'performance', 'reliability', 'traffic', 'features'];
const FEATURES: Feature[] = ['stream', 'reasoning_effort', 'client_protocol', 'task_type'];
const VIEW_ICONS: Record<View, typeof Gauge> = {
    efficiency: ChartNoAxesColumn,
    performance: Timer,
    reliability: RotateCcw,
    traffic: Waves,
    features: Gauge,
};
const display = (value: FormattedValue) => value.formatted.unit.includes('$') ? formatMoneyText(value) : value.formatted.value + value.formatted.unit;
const count = (value: number | null) => value === null ? '—' : display(formatCount(value));
const money = (value: number | null) => value === null ? '—' : value > 0 && value < 0.01 ? '$' + value.toPrecision(3) : formatMoneyText(formatMoney(value));
const duration = (value: number | null) => value === null ? '—' : display(formatTime(value));
const ratio = (part: number, total: number) => total > 0 ? (part / total * 100).toFixed(1) + '%' : '—';

function Metric({
    label,
    value,
    hint,
    emphasis,
    embedded,
}: {
    label: string;
    value: string;
    hint?: string;
    emphasis?: boolean;
    embedded?: boolean;
}) {
    return (
        <div
            className={cn(
                'min-w-0',
                embedded
                    ? 'rounded-xl border border-border/50 bg-muted/25 px-3 py-2.5'
                    : 'rounded-2xl border border-border/70 bg-background/80 p-3.5',
            )}
        >
            <dt className="truncate text-xs text-muted-foreground">{label}</dt>
            <dd className={cn('mt-1.5 break-words font-semibold tabular-nums', emphasis ? 'text-2xl' : 'text-lg')}>{value}</dd>
            {hint && <p className="mt-1 text-xs leading-relaxed text-muted-foreground">{hint}</p>}
        </div>
    );
}

export function AnalysisDetails({ query }: Props) {
    const t = useTranslations('analytics.detail');
    const tFilter = useTranslations('analytics.filter');
    const locale = useLocale();
    const shouldReduceMotion = useReducedMotion() ?? false;
    const tabScrollerRef = useRef<HTMLDivElement>(null);
    const [view, setView] = useState<View>('efficiency');
    const [feature, setFeature] = useState<Feature>('stream');
    const [trafficMetric, setTrafficMetric] = useState<'requests' | 'cost'>('requests');
    const data = query.data;
    const details = data?.details;
    const timeLabel = (value: string | number | null) => value === null || value === '' ? '—' : new Date(value).toLocaleString(locale, { year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' });
    const hourly = useMemo(() => details?.hourly.map((point) => ({
        hour: point.hour,
        value: trafficMetric === 'cost' ? point.input_cost + point.output_cost : point.request_count,
    })) ?? [], [details, trafficMetric]);
    const hourLabels = useMemo(() => {
        const buckets = Array.from({ length: 24 }, (_, hour) => ({ hour, requests: 0 }));
        for (const point of details?.hourly ?? []) {
            // RFC3339 包含服务器时区，直接读取日历小时，避免被浏览器时区改写。
            const hour = Number(point.hour.slice(11, 13));
            buckets[hour].requests += point.request_count;
        }
        return buckets;
    }, [details]);
    if (!data || !details) return null;
    const summary = data.summary;
    const coverage = details.coverage;
    // “全部”没有指定起始日，按当前筛选下最早的统计日比较。两者均为服务器日历日 YYYYMMDD。
    const rangeStart = data.resolved_start_date || data.available_from;
    const coverageLabel = coverage.available_from_ms === null
        ? t('noCollection')
        : rangeStart && rangeStart < coverage.available_from
            ? t('coverage', { date: timeLabel(coverage.available_from_ms), count: coverage.sample_count })
            : t('matchingRequests', { count: coverage.sample_count });
    const scrollEdgeTab = (tab: HTMLButtonElement) => {
        const scroller = tabScrollerRef.current;
        if (!scroller || scroller.scrollWidth <= scroller.clientWidth) return;

        const bounds = scroller.getBoundingClientRect();
        const item = tab.getBoundingClientRect();
        const margin = Math.min(item.width, bounds.width / 4);
        if (item.left - bounds.left >= margin && bounds.right - item.right >= margin) return;
        scroller.scrollBy({
            left: item.left - bounds.left + (item.width - bounds.width) / 2,
            behavior: shouldReduceMotion || tab.matches(':focus-visible') ? 'instant' : 'smooth',
        });
    };
    const samples = (value: number) => t('samples', { count: value });
    const distribution = (label: string, value: AnalyticsDistribution) => (
        <div className="min-w-0 rounded-2xl border border-border/70 bg-background/80 p-4">
            <h4 className="text-sm font-medium">{label}</h4>
            <dl className="mt-2.5 grid grid-cols-2 gap-2.5">
                <Metric label={t('p50')} value={duration(value.p50)} embedded />
                <Metric label={t('p95')} value={duration(value.p95)} embedded />
            </dl>
            <p className="mt-2.5 text-xs text-muted-foreground">{samples(value.sample_count)}</p>
        </div>
    );
    const featureRows: AnalyticsFeatureRow[] = details[
        feature === 'stream' ? 'by_stream' : feature === 'reasoning_effort' ? 'by_reasoning_effort' : feature === 'client_protocol' ? 'by_client_protocol' : 'by_task_type'
    ];
    const featureName = (name: string) => {
        if (feature === 'stream') return t(name === 'true' ? 'streaming' : 'nonStreaming');
        if (feature === 'task_type' && t.has('task.' + name)) return t('task.' + name);
        return name || tFilter('unknown');
    };
    const peakHour = Math.max(...hourLabels.map((point) => point.requests));

    return (
        <section className="rounded-3xl border border-border bg-card p-4 text-card-foreground">
            <Tabs value={view} onValueChange={(value) => setView(value as View)} className="gap-3">
                <div className="flex flex-col gap-3">
                    <div className="flex flex-wrap items-center justify-between gap-2">
                        <h3 className="text-base font-semibold">{t('title')}</h3>
                        <span className="max-w-full rounded-[calc(0.5lh+var(--spacing)+1px)] border border-border/70 bg-muted/25 px-2.5 py-1 text-xs text-muted-foreground">
                            {coverageLabel}
                        </span>
                    </div>
                    <div ref={tabScrollerRef} className="max-w-full overflow-x-auto pb-0.5">
                        <TabsList aria-label={t('viewLabel')}>
                            {VIEWS.map((item) => {
                                const Icon = VIEW_ICONS[item];
                                return (
                                    <TabsTrigger key={item} value={item} onClick={(event) => scrollEdgeTab(event.currentTarget)}>
                                        <Icon aria-hidden="true" />
                                        <span>{t('view.' + item)}</span>
                                    </TabsTrigger>
                                );
                            })}
                        </TabsList>
                    </div>
                    {(coverage.legacy_request_count > 0 || coverage.summary_source === 'request_metadata') && (
                        <div role="note" className="space-y-1 rounded-2xl border border-border/70 bg-muted/20 px-3.5 py-2.5 text-xs leading-relaxed text-muted-foreground">
                            {coverage.legacy_request_count > 0 && <p>{t('legacy', { count: coverage.legacy_request_count })}</p>}
                            {coverage.summary_source === 'request_metadata' && <p className="font-medium text-foreground">{t('metadataSource')}</p>}
                        </div>
                    )}
                </div>

                <TabsContents>
                    <TabsContent value="efficiency">
                        <dl className="grid grid-cols-2 gap-2.5 md:grid-cols-4">
                            <Metric label={t('inputTokens')} value={display(summary.input_token)} />
                            <Metric label={t('outputTokens')} value={display(summary.output_token)} />
                            <Metric label={t('cacheRead')} value={summary.observed_cached_token === null ? '—' : display(summary.observed_cached_token)} hint={t('cacheRatio') + ': ' + summary.cache_read_ratio.formatted + ' · ' + samples(summary.cache_ratio_sample_count)} />
                            <Metric label={t('averageCost')} value={summary.request_count.raw > 0 ? display(summary.average_cost) : '—'} />
                            <Metric label={t('inputCost')} value={display(summary.input_cost)} hint={t('costShare') + ': ' + ratio(summary.input_cost.raw, summary.total_cost.raw)} />
                            <Metric label={t('outputCost')} value={display(summary.output_cost)} hint={t('costShare') + ': ' + ratio(summary.output_cost.raw, summary.total_cost.raw)} />
                            <Metric label={t('cacheWrite')} value={count(details.tokens.cache_write_token)} hint={samples(details.tokens.cache_write_sample_count)} />
                            <Metric label={t('reasoningTokens')} value={count(details.tokens.reasoning_token)} hint={samples(details.tokens.reasoning_sample_count)} />
                        </dl>
                        <p className="mt-3 text-xs leading-relaxed text-muted-foreground">{t('cacheNote')}</p>
                    </TabsContent>

                    <TabsContent value="performance">
                        <dl className="grid grid-cols-2 gap-2.5 md:grid-cols-4">
                            <Metric label={t('averageDuration')} value={summary.request_count.raw > 0 ? display(summary.average_wait_time) : '—'} />
                            <Metric label={t('outputSpeed')} value={details.performance.stream_output_tokens_per_second.value === null ? '—' : t('tokensPerSecond', { value: details.performance.stream_output_tokens_per_second.value.toFixed(1) })} hint={samples(details.performance.stream_output_tokens_per_second.sample_count)} />
                            <Metric label={t('speedP50')} value={details.performance.stream_output_tokens_per_second.p50 === null ? '—' : t('tokensPerSecond', { value: details.performance.stream_output_tokens_per_second.p50.toFixed(1) })} />
                            <Metric label={t('speedP95')} value={details.performance.stream_output_tokens_per_second.p95 === null ? '—' : t('tokensPerSecond', { value: details.performance.stream_output_tokens_per_second.p95.toFixed(1) })} />
                        </dl>
                        <div className="mt-3 grid gap-3 md:grid-cols-2">{distribution(t('firstToken'), details.performance.ttft_ms)}{distribution(t('totalDuration'), details.performance.total_duration_ms)}</div>
                        <p className="mt-3 text-xs leading-relaxed text-muted-foreground">{t('performanceNote')}</p>
                    </TabsContent>

                    <TabsContent value="reliability">
                        <dl className="grid grid-cols-2 gap-2.5 md:grid-cols-4">
                            <Metric label={t('failedRequests')} value={display(summary.request_failed)} />
                            <Metric label={t('retryRequests')} value={coverage.sample_count > 0 ? count(details.reliability.retry_requests) : '—'} hint={t('retryRate') + ': ' + ratio(details.reliability.retry_requests, coverage.sample_count)} />
                            <Metric label={t('recoveredRequests')} value={coverage.sample_count > 0 ? count(details.reliability.recovered_requests) : '—'} hint={t('recoveryRate') + ': ' + ratio(details.reliability.recovered_requests, details.reliability.retry_requests)} />
                            <Metric label={t('executedAttempts')} value={coverage.sample_count > 0 ? count(details.reliability.executed_attempts) : '—'} />
                            <Metric label={t('retryAttempts')} value={coverage.sample_count > 0 ? count(details.reliability.retry_attempts) : '—'} />
                            <Metric label={t('circuitSkips')} value={coverage.sample_count > 0 ? count(details.reliability.circuit_break_skips) : '—'} />
                            <Metric label={t('otherSkips')} value={coverage.sample_count > 0 ? count(details.reliability.other_skips) : '—'} />
                        </dl>
                        <div className="mt-3 grid gap-3 md:grid-cols-2">
                            <div className="rounded-2xl border border-border/70 bg-background/80 p-4"><h4 className="mb-2 text-sm font-medium">{t('errorCategory')}</h4><Table><TableHeader><TableRow><TableHead>{t('category')}</TableHead><TableHead className="text-right">{t('requests')}</TableHead></TableRow></TableHeader><TableBody>
                                {details.by_error_category.map((item) => <TableRow key={item.name}><TableCell>{t.has('error.' + item.name) ? t('error.' + item.name) : item.name || tFilter('unknown')}</TableCell><TableCell className="text-right tabular-nums">{count(item.count)}</TableCell></TableRow>)}
                                {details.by_error_category.length === 0 && <TableRow><TableCell colSpan={2} className="text-muted-foreground">{t('noSamples')}</TableCell></TableRow>}
                            </TableBody></Table></div>
                            <div className="rounded-2xl border border-border/70 bg-background/80 p-4"><h4 className="mb-2 text-sm font-medium">{t('statusCodes')}</h4><Table><TableHeader><TableRow><TableHead>{t('statusCode')}</TableHead><TableHead className="text-right">{t('requests')}</TableHead></TableRow></TableHeader><TableBody>
                                {details.by_status_code.map((item) => <TableRow key={item.status_code}><TableCell>{item.status_code || t('noUpstreamResponse')}</TableCell><TableCell className="text-right tabular-nums">{count(item.count)}</TableCell></TableRow>)}
                                {details.by_status_code.length === 0 && <TableRow><TableCell colSpan={2} className="text-muted-foreground">{t('noSamples')}</TableCell></TableRow>}
                            </TableBody></Table></div>
                        </div>
                        <p className="mt-3 text-xs leading-relaxed text-muted-foreground">{t('retryNote')}</p>
                    </TabsContent>

                    <TabsContent value="traffic">
                        <dl className="grid grid-cols-2 gap-2.5"><Metric label={t('peakRpm')} value={count(details.peaks.rpm)} hint={timeLabel(details.peaks.rpm_at)} /><Metric label={t('peakTpm')} value={count(details.peaks.tpm)} hint={timeLabel(details.peaks.tpm_at)} /></dl>
                        <div className="mt-4 flex flex-wrap items-center justify-between gap-3"><h4 className="text-sm font-medium">{t('hourly')}</h4><Select value={trafficMetric} onValueChange={(value) => setTrafficMetric(value as typeof trafficMetric)}><SelectTrigger aria-label={t('trafficMetric')} size="sm" className="w-32"><SelectValue /></SelectTrigger><SelectContent><SelectItem value="requests">{t('requests')}</SelectItem><SelectItem value="cost">{t('cost')}</SelectItem></SelectContent></Select></div>
                        {hourly.length === 0 ? <p className="py-8 text-center text-sm text-muted-foreground">{t('noSamples')}</p> : <div className="mt-3 rounded-2xl border border-border/70 bg-background/80 p-3"><ChartContainer config={{ value: { label: t(trafficMetric) } }} className="h-56 w-full">
                            <BarChart accessibilityLayer data={hourly} margin={{ right: 12 }}><CartesianGrid vertical={false} strokeDasharray="3 3" /><XAxis dataKey="hour" tickLine={false} axisLine={false} minTickGap={36} tickFormatter={(value: string) => value.slice(5, 16).replace('T', ' ')} /><YAxis width={64} tickLine={false} axisLine={false} tickFormatter={(value: number) => trafficMetric === 'cost' ? money(value) : count(value)} /><ChartTooltip content={<ChartTooltipContent labelFormatter={(value) => timeLabel(String(value))} formatter={(value) => <div className="flex w-full items-center justify-between gap-4"><span className="text-muted-foreground">{t(trafficMetric)}</span><span className="font-mono font-medium tabular-nums text-foreground">{trafficMetric === 'cost' ? money(Number(value)) : count(Number(value))}</span></div>} />} /><Bar dataKey="value" fill="var(--chart-1)" radius={[4, 4, 0, 0]} maxBarSize={56} isAnimationActive={!shouldReduceMotion} animationDuration={DURATION.panel * 1000} animationEasing="ease-in-out" /></BarChart>
                        </ChartContainer></div>}
                        <h4 className="mt-4 text-sm font-medium">{t('hourHeatmap')}</h4>
                        <div className="mt-2 grid grid-cols-6 gap-1.5 sm:grid-cols-8 lg:grid-cols-12">{hourLabels.map((point) => {
                            const intensity = peakHour > 0 && point.requests > 0 ? point.requests / peakHour : 0;
                            const highLoad = intensity >= 0.45;
                            return (
                                <div
                                    key={point.hour}
                                    title={t('hourValue', { hour: point.hour, count: point.requests })}
                                    className={cn(
                                        'rounded-xl border border-border/60 bg-background/80 px-1.5 py-2 text-center text-[11px] tabular-nums',
                                        highLoad && 'border-primary/40 text-primary-foreground',
                                    )}
                                    style={{ backgroundColor: intensity > 0 ? `color-mix(in oklch, var(--primary) ${Math.round(intensity * 60) + 8}%, var(--background))` : undefined }}
                                >
                                    <span className={highLoad ? 'text-primary-foreground/80' : 'text-muted-foreground'}>{String(point.hour).padStart(2, '0')}</span>
                                    <span className="mt-0.5 block font-semibold">{coverage.sample_count > 0 ? point.requests : '—'}</span>
                                </div>
                            );
                        })}</div>
                        <p className="mt-3 text-xs leading-relaxed text-muted-foreground">{t('trafficNote')}</p>
                    </TabsContent>

                    <TabsContent value="features">
                        <div><Select value={feature} onValueChange={(value) => setFeature(value as Feature)}><SelectTrigger aria-label={t('featureLabel')} size="sm" className="w-44"><SelectValue /></SelectTrigger><SelectContent>{FEATURES.map((item) => <SelectItem key={item} value={item}>{t('feature.' + item)}</SelectItem>)}</SelectContent></Select></div>
                        <div className="mt-3 overflow-x-auto rounded-2xl border border-border/70 bg-background/80 p-2"><Table><TableHeader><TableRow><TableHead>{t('category')}</TableHead><TableHead className="text-right">{t('requests')}</TableHead><TableHead className="text-right">{t('successRate')}</TableHead><TableHead className="text-right">{t('inputTokens')}</TableHead><TableHead className="text-right">{t('outputTokens')}</TableHead><TableHead className="text-right">{t('cost')}</TableHead><TableHead className="text-right">{t('averageCost')}</TableHead><TableHead className="text-right">{t('durationP95')}</TableHead><TableHead className="text-right">{t('ttftP50')}</TableHead><TableHead className="text-right">{t('outputSpeed')}</TableHead></TableRow></TableHeader><TableBody>
                            {featureRows.map((row) => <TableRow key={row.name}><TableCell className="font-medium">{featureName(row.name)}</TableCell><TableCell className="text-right tabular-nums">{count(row.sample_count)}</TableCell><TableCell className="text-right tabular-nums">{ratio(row.request_success, row.sample_count)}</TableCell><TableCell className="text-right tabular-nums">{count(row.input_token)}</TableCell><TableCell className="text-right tabular-nums">{count(row.output_token)}</TableCell><TableCell className="text-right tabular-nums">{money(row.input_cost + row.output_cost)}</TableCell><TableCell className="text-right tabular-nums">{row.sample_count > 0 ? money((row.input_cost + row.output_cost) / row.sample_count) : '—'}</TableCell><TableCell className="text-right tabular-nums">{duration(row.total_duration_ms.p95)}</TableCell><TableCell className="text-right tabular-nums">{duration(row.ttft_ms.p50)}</TableCell><TableCell className="text-right tabular-nums">{row.stream_output_tokens_per_second.value === null ? '—' : t('tokensPerSecond', { value: row.stream_output_tokens_per_second.value.toFixed(1) })}</TableCell></TableRow>)}
                            {featureRows.length === 0 && <TableRow><TableCell colSpan={10} className="text-muted-foreground">{t('noSamples')}</TableCell></TableRow>}
                        </TableBody></Table></div>
                    </TabsContent>
                </TabsContents>
            </Tabs>
        </section>
    );
}
