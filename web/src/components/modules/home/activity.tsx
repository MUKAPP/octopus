import { useStatsDaily, useStatsToday, type StatsDailyFormatted } from '@/api/stats';
import { useMemo, useRef, useLayoutEffect, useState, useCallback, useEffect } from 'react';
import { createPortal } from 'react-dom';
import { useTranslations } from 'use-intl';
import { Fragment } from 'react';
import { Loader2 } from 'lucide-react';
import dayjs from 'dayjs';
import { getOverlayScrollbarViewport } from '@/lib/overlay-scrollbars';
import { formatMoneyText } from '@/lib/utils';
import { InlineRetry } from '@/components/common/InlineRetry';

interface StatsDailyData {
    dateStr: string;
    isFuture: boolean;
    formatted: StatsDailyFormatted | null;
}

const ACTIVITY_LEVELS = [
    { min: 5000, level: 4 },
    { min: 2000, level: 3 },
    { min: 1000, level: 2 },
    { min: 1, level: 1 }
];

function getActivityLevel(value: number): number {
    if (value === 0) return 0;
    return ACTIVITY_LEVELS.find(level => value >= level.min)?.level || 1;
}

export function Activity() {
    const dailyQuery = useStatsDaily();
    const todayQuery = useStatsToday();
    const statsDailyFormatted = dailyQuery.data;
    const todayDate = todayQuery.data?.date;
    const hasData = statsDailyFormatted !== undefined && todayDate !== undefined;
    const isError = dailyQuery.isError || todayQuery.isError;
    const isRetrying = dailyQuery.isFetching || todayQuery.isFetching;
    const isLoading = !isError && !hasData;
    const refetch = () => Promise.allSettled(
        [dailyQuery, todayQuery].filter((query) => query.isError).map((query) => query.refetch()),
    );
    const scrollRef = useRef<HTMLDivElement>(null);
    const containerRef = useRef<HTMLDivElement>(null);
    const t = useTranslations('home.activity');
    const tHome = useTranslations('home');

    const [tooltip, setTooltip] = useState<{ day: StatsDailyData; x: number; y: number; visible: boolean } | null>(null);
    const [pinnedDateStr, setPinnedDateStr] = useState<string | null>(null);

    const showTooltip = useCallback((day: StatsDailyData, target: HTMLElement) => {
        const rect = target.getBoundingClientRect();
        setTooltip({ day, x: rect.left + rect.width / 2, y: rect.top, visible: true });
    }, []);

    const hideTooltip = useCallback(() => {
        setTooltip((current) => current ? { ...current, visible: false } : null);
    }, []);

    const days = useMemo(() => {
        if (!statsDailyFormatted || !todayDate) return [];
        const formattedMap = new Map(statsDailyFormatted.map(stat => [stat.date, stat]));

        const today = dayjs(todayDate);
        const startDate = today.subtract(today.day() + 53 * 7, 'day');

        const result: StatsDailyData[] = [];

        for (let i = 0; i < 54 * 7; i++) {
            const currentDate = startDate.add(i, 'day');
            const dateStr = currentDate.format('YYYYMMDD');

            result.push({
                dateStr,
                isFuture: currentDate.isAfter(today, 'day'),
                formatted: formattedMap.get(dateStr) || null
            });
        }

        return result;
    }, [statsDailyFormatted, todayDate]);

    const [maskImage, setMaskImage] = useState('none');

    const checkScroll = useCallback(() => {
        if (!scrollRef.current) return;
        const { scrollLeft, scrollWidth, clientWidth } = scrollRef.current;
        const maxScroll = Math.max(0, scrollWidth - clientWidth);
        if (maxScroll <= 1) {
            setMaskImage('none');
            return;
        }
        const leftOverflow = Math.max(0, scrollLeft);
        const rightOverflow = Math.max(0, maxScroll - scrollLeft);
        // 渐出宽度随该侧已卷出距离平滑增长，不再做生硬阶跃或透明段截断。
        const maxFade = 44;
        const rampDistance = 48;
        const leftFade = leftOverflow <= 1 ? 0 : Math.min(maxFade, (leftOverflow / rampDistance) * maxFade);
        const rightFade = rightOverflow <= 1 ? 0 : Math.min(maxFade, (rightOverflow / rampDistance) * maxFade);

        if (leftFade <= 0 && rightFade <= 0) {
            setMaskImage('none');
        } else if (leftFade <= 0) {
            setMaskImage(`linear-gradient(to right, black 0px, black calc(100% - ${rightFade.toFixed(1)}px), transparent 100%)`);
        } else if (rightFade <= 0) {
            setMaskImage(`linear-gradient(to right, transparent 0px, black ${leftFade.toFixed(1)}px, black 100%)`);
        } else {
            setMaskImage(`linear-gradient(to right, transparent 0px, black ${leftFade.toFixed(1)}px, black calc(100% - ${rightFade.toFixed(1)}px), transparent 100%)`);
        }
    }, []);

    useLayoutEffect(() => {
        const scrollToRight = () => {
            if (scrollRef.current) {
                scrollRef.current.scrollLeft = scrollRef.current.scrollWidth;
                checkScroll();
            }
        };
        scrollToRight();
        window.addEventListener('resize', scrollToRight);
        return () => window.removeEventListener('resize', scrollToRight);
    }, [days, isLoading, checkScroll]);

    useEffect(() => {
        if (!pinnedDateStr) return;
        const handlePointerDown = (event: PointerEvent) => {
            const target = getOverlayScrollbarViewport(event.target) ?? event.target as Node | null;
            if (containerRef.current && !containerRef.current.contains(target)) {
                setPinnedDateStr(null);
                hideTooltip();
            }
        };
        document.addEventListener('pointerdown', handlePointerDown, true);
        return () => document.removeEventListener('pointerdown', handlePointerDown, true);
    }, [pinnedDateStr, hideTooltip]);

    return (
        <section ref={containerRef} className="rounded-3xl bg-card border-border border text-card-foreground">
            <div className="flex flex-wrap items-center justify-between gap-2 px-4 sm:px-5 pt-4 pb-1">
                <div className="flex items-center gap-2">
                    <h2 className="text-base font-semibold">{t('title')}</h2>
                    <span className="text-xs text-muted-foreground">{t('subtitle')}</span>
                </div>
                <div className="flex items-center gap-1.5 text-[11px] text-muted-foreground" aria-hidden="true">
                    <span>{t('less')}</span>
                    <div className="flex items-center gap-1">
                        {[0, 1, 2, 3, 4].map((level) => (
                            <span
                                key={level}
                                className="size-2.5 rounded-[3px]"
                                style={{
                                    backgroundColor:
                                        level === 0
                                            ? 'var(--muted)'
                                            : `color-mix(in oklch, var(--primary) ${level * 25}%, var(--muted))`,
                                }}
                            />
                        ))}
                    </div>
                    <span>{t('more')}</span>
                </div>
            </div>
            {isError && hasData && (
                <div role="alert" className="mx-4 mt-3 flex items-center justify-between gap-3 rounded-2xl border border-destructive/30 bg-destructive/5 px-4 py-3 text-sm text-muted-foreground">
                    <span>{tHome('feedback.loadFailed')}</span>
                    <InlineRetry onRetry={() => void refetch()} isRetrying={isRetrying} label={tHome('feedback.retry')} className="shrink-0" />
                </div>
            )}
            <div
                ref={scrollRef}
                onScroll={checkScroll}
                className="overflow-x-auto scrollbar mx-4 pb-4 pt-3"
                style={{ maskImage, WebkitMaskImage: maskImage }}
            >
                {isLoading && !hasData ? (
                    <div className="flex h-[7.375rem] items-center justify-center">
                        <Loader2 className="size-8 animate-spin motion-reduce:animate-none text-muted-foreground" role="status" aria-label={tHome('feedback.loading')} />
                    </div>
                ) : isError && !hasData ? (
                    <div role="alert" className="flex h-[7.375rem] flex-col items-center justify-center gap-3 text-sm text-muted-foreground">
                        <p>{tHome('feedback.loadFailed')}</p>
                        <InlineRetry onRetry={() => void refetch()} isRetrying={isRetrying} label={tHome('feedback.retry')} />
                    </div>
                ) : (
                    <div className="ml-auto w-fit">
                    <div className="activity-heatmap-grid grid gap-1">
                        {days.map((day) => {
                            if (day.isFuture) {
                                return <div key={day.dateStr} />;
                            }

                            const level = getActivityLevel(day.formatted?.request_count.raw ?? 0);

                            const requestCount = day.formatted?.request_count.raw ?? 0;
                            const dateLabel = dayjs(day.dateStr, 'YYYYMMDD').format('YYYY-MM-DD');
                            const isPinned = pinnedDateStr === day.dateStr;

                            return (
                                <button
                                    key={day.dateStr}
                                    type="button"
                                    aria-label={`${dateLabel}, ${t('requestCount')} ${requestCount}`}
                                    aria-pressed={isPinned}
                                    className="activity-heatmap-cell group relative flex h-full w-full items-center justify-center rounded-sm p-0 focus-visible:z-10 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
                                    onMouseEnter={(event) => {
                                        if (!window.matchMedia('(hover: hover) and (pointer: fine)').matches) return;
                                        if (!pinnedDateStr) showTooltip(day, event.currentTarget);
                                    }}
                                    onMouseLeave={() => {
                                        if (!pinnedDateStr) hideTooltip();
                                    }}
                                    onFocus={(event) => showTooltip(day, event.currentTarget)}
                                    onBlur={() => {
                                        if (!isPinned) hideTooltip();
                                    }}
                                    onClick={(event) => {
                                        if (isPinned) {
                                            setPinnedDateStr(null);
                                            hideTooltip();
                                            return;
                                        }
                                        setPinnedDateStr(day.dateStr);
                                        showTooltip(day, event.currentTarget);
                                    }}
                                    onKeyDown={(event) => {
                                        if (event.key !== 'Escape') return;
                                        setPinnedDateStr(null);
                                        hideTooltip();
                                    }}
                                >
                                    <span
                                        aria-hidden="true"
                                        className="size-full rounded-sm transition-[scale,background-color] ease-emphasized motion-safe:group-active:scale-95 motion-reduce:transition-none motion-safe:[@media(hover:hover)_and_(pointer:fine)]:group-hover:scale-150 motion-safe:group-focus-visible:scale-150"
                                        style={{ backgroundColor: level === 0 ? 'var(--muted)' : `color-mix(in oklch, var(--primary) ${level * 25}%, var(--muted))` }}
                                    />
                                </button>
                            );
                        })}
                    </div>
                    </div>
                )}
            </div>
            {tooltip && typeof document !== 'undefined' && createPortal(
                (() => {
                    const viewportW = window.innerWidth;
                    const isNarrow = viewportW < 400;
                    const isLeft = !isNarrow && tooltip.x < 200;
                    const isRight = !isNarrow && tooltip.x > viewportW - 200;
                    const isTop = tooltip.y < window.innerHeight / 2;
                    const clampedX = isNarrow
                        ? Math.min(Math.max(tooltip.x, 108), Math.max(108, viewportW - 108))
                        : tooltip.x;
                    const tooltipDate = dayjs(tooltip.day.dateStr, 'YYYYMMDD');
                    const tooltipDateLabel = tooltipDate.isValid() ? tooltipDate.format('YYYY-MM-DD') : tooltip.day.dateStr;

                    let transform = 'translate(-50%, 15%)';
                    if (!isTop && !isLeft && !isRight) {
                        transform = 'translate(-50%, -105%)';
                    } else if (isTop && isLeft) {
                        transform = 'translate(10%, 15%)';
                    } else if (isTop && isRight) {
                        transform = 'translate(-110%, 15%)';
                    } else if (!isTop && isLeft) {
                        transform = 'translate(10%, -105%)';
                    } else if (!isTop && isRight) {
                        transform = 'translate(-110%, -105%)';
                    }

                    return (
                        <div
                            className={`fixed z-[80] w-fit min-w-max rounded-xl border border-border bg-popover p-3 text-sm text-popover-foreground shadow-md transition-opacity duration-200 motion-reduce:transition-none pointer-events-none ${tooltip.visible ? 'opacity-100' : 'opacity-0'}`}
                            style={{
                                left: clampedX,
                                top: tooltip.y,
                                transform
                            }}
                        >
                            <div className="space-y-2">
                                <p className="font-semibold text-popover-foreground">{tooltipDateLabel}</p>
                                {tooltip.day.formatted ? (
                                    <div className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 items-center text-muted-foreground">
                                        {[
                                            { labelKey: 'requestCount', text: `${tooltip.day.formatted.request_count.formatted.value}${tooltip.day.formatted.request_count.formatted.unit}` },
                                            { labelKey: 'waitTime', text: `${tooltip.day.formatted.wait_time.formatted.value}${tooltip.day.formatted.wait_time.formatted.unit}` },
                                            { labelKey: 'totalToken', text: `${tooltip.day.formatted.total_token.formatted.value}${tooltip.day.formatted.total_token.formatted.unit}` },
                                            { labelKey: 'totalCost', text: formatMoneyText(tooltip.day.formatted.total_cost) },
                                        ].map((item, index) => (
                                            <Fragment key={index}>
                                                <span className="wrap-break-word">{t(item.labelKey)}</span>
                                                <span className="text-popover-foreground font-medium text-right tabular-nums">{item.text}</span>
                                            </Fragment>
                                        ))}
                                    </div>
                                ) : (
                                    <p className="text-muted-foreground">{t('noData')}</p>
                                )}
                            </div>
                        </div>
                    );
                })(),
                document.body
            )}
        </section>
    );
}
