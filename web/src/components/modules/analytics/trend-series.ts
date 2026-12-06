import type { AnalyticsMetricsFormatted, AnalyticsResponseFormatted } from '@/api/endpoints/analytics';
import type { AnalyticsChartMetric } from './store';

export const TREND_METRIC_KEYS = {
    cost: 'total_cost',
    count: 'request_count',
    tokens: 'total_token',
    input: 'input_token',
    output: 'output_token',
    cached: 'observed_cached_token',
    cacheRatio: 'cache_read_ratio',
    success: 'success_rate',
    failed: 'request_failed',
    latency: 'average_wait_time',
} as const satisfies Record<AnalyticsChartMetric, keyof AnalyticsMetricsFormatted>;

export interface TrendSeriesPoint {
    bucket: string;
    axisLabel: string;
    tooltipLabel: string;
    value: number | null;
}

const MS_PER_DAY = 86_400_000;

function parseYmdUTC(ymd: string): number {
    return Date.UTC(Number(ymd.slice(0, 4)), Number(ymd.slice(4, 6)) - 1, Number(ymd.slice(6, 8)));
}

function formatUTCYmd(ms: number): string {
    const d = new Date(ms);
    const y = d.getUTCFullYear();
    const m = String(d.getUTCMonth() + 1).padStart(2, '0');
    const day = String(d.getUTCDate()).padStart(2, '0');
    return `${y}${m}${day}`;
}

function formatDashed(ymd: string): string {
    if (ymd.length !== 8) return ymd;
    return `${ymd.slice(0, 4)}-${ymd.slice(4, 6)}-${ymd.slice(6, 8)}`;
}

function formatSlashMD(ymd: string): string {
    return `${ymd.slice(4, 6)}/${ymd.slice(6, 8)}`;
}

function formatSlashYMD(ymd: string): string {
    return `${ymd.slice(0, 4)}/${ymd.slice(4, 6)}/${ymd.slice(6, 8)}`;
}

function alignMondayUTC(ms: number): number {
    const weekday = (new Date(ms).getUTCDay() + 6) % 7;
    return ms - weekday * MS_PER_DAY;
}

function parseServerClock(serverNow: string): { today: string; hour: number } {
    const match = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):/.exec(serverNow);
    if (match) {
        return {
            today: `${match[1]}${match[2]}${match[3]}`,
            hour: Number(match[4]),
        };
    }
    const now = new Date();
    const y = now.getFullYear();
    const m = String(now.getMonth() + 1).padStart(2, '0');
    const d = String(now.getDate()).padStart(2, '0');
    return {
        today: `${y}${m}${d}`,
        hour: now.getHours(),
    };
}

function resolveBucketValue(
    item: AnalyticsResponseFormatted['trend'][number] | undefined,
    data: AnalyticsResponseFormatted,
    chartMetric: AnalyticsChartMetric,
    isFuture: boolean,
): number | null {
    if (isFuture) return null;
    if (item) {
        if ((chartMetric === 'success' || chartMetric === 'latency') && item.metrics.request_count.raw === 0) {
            return null;
        }
        return item.metrics[TREND_METRIC_KEYS[chartMetric]]?.raw ?? null;
    }
    if (chartMetric === 'cacheRatio' || chartMetric === 'success' || chartMetric === 'latency') {
        return null;
    }
    if (chartMetric === 'cached') {
        return data.summary.observed_cached_token !== null ? 0 : null;
    }
    return 0;
}

export function buildTrendSeries(
    data: AnalyticsResponseFormatted | undefined,
    chartMetric: AnalyticsChartMetric,
): TrendSeriesPoint[] {
    if (!data || data.trend.length === 0) return [];

    const { today: serverToday, hour: serverHour } = parseServerClock(data.server_now);
    const firstDataDate = data.trend[0].date;
    const lastDataDate = data.trend[data.trend.length - 1].date;

    let startDate = data.resolved_start_date || firstDataDate;
    let endDate = data.resolved_end_date || lastDataDate;
    if (endDate > serverToday) {
        endDate = lastDataDate > serverToday ? lastDataDate : serverToday;
    }
    if (startDate > endDate) {
        startDate = firstDataDate;
        endDate = lastDataDate;
    }

    const bucketMap = new Map<string, AnalyticsResponseFormatted['trend'][number]>();
    const lastDataHourByDate = new Map<string, number>();
    for (const point of data.trend) {
        bucketMap.set(point.bucket, point);
        if (point.bucket.length >= 13 && point.bucket[10] === 'T') {
            const hour = Number(point.bucket.slice(11, 13));
            if (Number.isFinite(hour)) {
                const prev = lastDataHourByDate.get(point.date) ?? -1;
                if (hour > prev) {
                    lastDataHourByDate.set(point.date, hour);
                }
            }
        }
    }

    const points: TrendSeriesPoint[] = [];
    const granularity = data.trend_granularity;

    if (granularity === 'hour' || granularity === '3h' || granularity === '6h') {
        const step = granularity === 'hour' ? 1 : granularity === '3h' ? 3 : 6;
        const isSingleDay = granularity === 'hour' && startDate === endDate;
        const startMs = parseYmdUTC(startDate);
        const endMs = parseYmdUTC(endDate);

        for (let ms = startMs; ms <= endMs; ms += MS_PER_DAY) {
            const day = formatUTCYmd(ms);
            const dashedDay = formatDashed(day);
            const md = formatSlashMD(day);
            const lastDataHour = lastDataHourByDate.get(day) ?? -1;
            const currentSlotStart = Math.floor(serverHour / step) * step;
            const cutoffHour = day === serverToday
                ? Math.max(currentSlotStart, lastDataHour)
                : day > serverToday
                    ? lastDataHour
                    : 24 - step;

            const loopEnd = isSingleDay ? 24 - step : cutoffHour;
            for (let h = 0; h <= loopEnd; h += step) {
                const hh = String(h).padStart(2, '0');
                const endHH = String(h + step).padStart(2, '0');
                const bucket = `${dashedDay}T${hh}:00`;
                const isFuture = h > cutoffHour;
                points.push({
                    bucket,
                    axisLabel: isSingleDay ? `${hh}:00` : `${md} ${hh}:00`,
                    tooltipLabel: `${dashedDay} ${hh}:00 – ${endHH}:00`,
                    value: resolveBucketValue(bucketMap.get(bucket), data, chartMetric, isFuture),
                });
            }
        }
        return points;
    }

    if (granularity === 'week') {
        const startMondayMs = alignMondayUTC(parseYmdUTC(startDate));
        const endMondayMs = alignMondayUTC(parseYmdUTC(endDate));
        const startMondayYmd = formatUTCYmd(startMondayMs);
        const endMondayYmd = formatUTCYmd(endMondayMs);
        const multiYear = startMondayYmd.slice(0, 4) !== endMondayYmd.slice(0, 4);

        for (let ms = startMondayMs; ms <= endMondayMs; ms += 7 * MS_PER_DAY) {
            const mondayYmd = formatUTCYmd(ms);
            const sundayYmd = formatUTCYmd(ms + 6 * MS_PER_DAY);
            const bucket = formatDashed(mondayYmd);
            points.push({
                bucket,
                axisLabel: multiYear ? formatSlashYMD(mondayYmd) : formatSlashMD(mondayYmd),
                tooltipLabel: `${formatDashed(mondayYmd)} – ${formatDashed(sundayYmd)}`,
                value: resolveBucketValue(bucketMap.get(bucket), data, chartMetric, false),
            });
        }
        return points;
    }

    if (granularity === 'month') {
        let year = Number(startDate.slice(0, 4));
        let month = Number(startDate.slice(4, 6));
        const endYear = Number(endDate.slice(0, 4));
        const endMonth = Number(endDate.slice(4, 6));

        while (year < endYear || (year === endYear && month <= endMonth)) {
            const mm = String(month).padStart(2, '0');
            const bucket = `${year}-${mm}`;
            points.push({
                bucket,
                axisLabel: bucket,
                tooltipLabel: bucket,
                value: resolveBucketValue(bucketMap.get(bucket), data, chartMetric, false),
            });
            month += 1;
            if (month > 12) {
                month = 1;
                year += 1;
            }
        }
        return points;
    }

    // day (default)
    const startMs = parseYmdUTC(startDate);
    const endMs = parseYmdUTC(endDate);
    const multiYear = startDate.slice(0, 4) !== endDate.slice(0, 4);
    for (let ms = startMs; ms <= endMs; ms += MS_PER_DAY) {
        const day = formatUTCYmd(ms);
        const bucket = formatDashed(day);
        points.push({
            bucket,
            axisLabel: multiYear ? formatSlashYMD(day) : formatSlashMD(day),
            tooltipLabel: bucket,
            value: resolveBucketValue(bucketMap.get(bucket), data, chartMetric, false),
        });
    }
    return points;
}
