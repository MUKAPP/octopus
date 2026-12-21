import { motion, useReducedMotion } from 'motion/react';
import { MessageSquare, Bot, DollarSign, Gauge, Loader2 } from 'lucide-react';
import { useTranslations } from 'use-intl';
import type { UseQueryResult } from '@tanstack/react-query';
import { AnimatedNumber } from '@/components/common/AnimatedNumber';
import { DURATION, EASING, REDUCED_MOTION_TRANSITION } from '@/lib/animations/fluid-transitions';
import { formatMoneyParts } from '@/lib/utils';
import type { AnalyticsResponseFormatted } from '@/api/endpoints/analytics';
import { InlineRetry } from '@/components/common/InlineRetry';

interface SummaryCardsProps {
    query: UseQueryResult<AnalyticsResponseFormatted>;
}

export function SummaryCards({ query }: SummaryCardsProps) {
    const t = useTranslations('analytics.summary');
    const tFeedback = useTranslations('analytics.feedback');
    const shouldReduceMotion = useReducedMotion() ?? false;

    if (query.isLoading && !query.data) {
        return (
            <div className="grid grid-cols-1 gap-4 md:grid-cols-2 lg:grid-cols-4">
                <div className="col-span-full flex min-h-40 items-center justify-center rounded-3xl border border-border bg-card text-muted-foreground">
                    <Loader2 className="size-8 animate-spin motion-reduce:animate-none" role="status" aria-label={tFeedback('loading')} />
                </div>
            </div>
        );
    }

    if (query.isError && !query.data) {
        return (
            <div className="grid grid-cols-1 gap-4 md:grid-cols-2 lg:grid-cols-4">
                <div role="alert" className="col-span-full flex min-h-40 flex-col items-center justify-center gap-3 rounded-3xl border border-destructive/30 bg-card p-4 text-center text-sm text-muted-foreground">
                    <p>{tFeedback('loadFailed')}</p>
                    <InlineRetry onRetry={() => void query.refetch()} isRetrying={query.isFetching} label={tFeedback('retry')} />
                </div>
            </div>
        );
    }

    const summary = query.data?.summary;

    const costParts = summary ? formatMoneyParts(summary.total_cost) : null;
    const cards = [
        {
            title: t('requests'),
            icon: MessageSquare,
            color: 'text-primary',
            bgColor: 'bg-primary/10',
            prefix: '',
            value: summary?.request_count.formatted.value,
            unit: summary?.request_count.formatted.unit,
        },
        {
            title: t('totalTokens'),
            icon: Bot,
            color: 'text-primary',
            bgColor: 'bg-chart-1/10',
            prefix: '',
            value: summary?.total_token.formatted.value,
            unit: summary?.total_token.formatted.unit,
        },
        {
            title: t('totalCost'),
            icon: DollarSign,
            color: 'text-primary',
            bgColor: 'bg-chart-2/10',
            prefix: costParts?.prefix ?? '',
            value: costParts?.value,
            unit: costParts?.suffix,
        },
        {
            title: t('successRate'),
            icon: Gauge,
            color: 'text-primary',
            bgColor: 'bg-chart-3/10',
            prefix: '',
            value: summary?.success_rate.formatted,
            unit: undefined,
        },
    ];

    return (
        <div className="grid grid-cols-2 gap-2 md:gap-3 lg:grid-cols-4">
            {query.isError && (
                <div role="alert" className="col-span-full flex items-center justify-between gap-3 rounded-2xl border border-destructive/30 bg-destructive/5 px-4 py-3 text-sm text-muted-foreground">
                    <span>{tFeedback('loadFailed')}</span>
                    <InlineRetry onRetry={() => void query.refetch()} isRetrying={query.isFetching} label={tFeedback('retry')} className="shrink-0" />
                </div>
            )}
            {cards.map((card, index) => (
                <motion.section
                    key={card.title}
                    className="flex min-w-0 flex-col gap-3 rounded-3xl border border-border bg-card p-3 text-card-foreground sm:flex-row sm:items-center sm:gap-4 sm:p-5"
                    initial={shouldReduceMotion ? { opacity: 0 } : { opacity: 0, y: 12, filter: 'blur(8px)' }}
                    animate={shouldReduceMotion ? { opacity: 1 } : { opacity: 1, y: 0, filter: 'blur(0px)' }}
                    transition={shouldReduceMotion ? REDUCED_MOTION_TRANSITION : {
                        duration: DURATION.page,
                        ease: EASING.easeOutExpo,
                        delay: index * 0.04,
                    }}
                >
                    <div className={`w-10 h-10 rounded-xl flex items-center justify-center shrink-0 ${card.bgColor} ${card.color}`}>
                        <card.icon className="w-5 h-5" />
                    </div>
                    <div className="flex min-w-0 flex-col">
                        <span className="truncate text-xs text-muted-foreground">{card.title}</span>
                        <div className="flex flex-wrap items-baseline gap-x-1">
                            <span className="text-lg font-medium tabular-nums sm:text-xl">
                                {card.prefix && <span className="mr-0.5 text-sm text-muted-foreground">{card.prefix}</span>}
                                {card.value === undefined ? ( '—'
                                ) : card.unit === undefined ? (
                                    card.value
                                ) : (
                                    <AnimatedNumber value={card.value} />
                                )}
                            </span>
                            {card.unit && (
                                <span className="text-xs text-muted-foreground sm:text-sm">{card.unit}</span>
                            )}
                        </div>
                    </div>
                </motion.section>
            ))}
        </div>
    );
}
