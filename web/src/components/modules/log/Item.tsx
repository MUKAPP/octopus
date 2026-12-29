import { useMemo, useState, useEffect, useRef, useSyncExternalStore, type ReactNode } from 'react';
import { AnimatePresence, motion, useReducedMotion } from 'motion/react';
import { Clock, Cpu, Zap, ArrowDownToLine, ArrowUpFromLine, DollarSign, ArrowRight, ArrowDown, Send, MessageSquare, Loader2, RotateCw, Pin, KeyRound, Gauge, Square, ChevronDown, Code2, FlaskConical } from 'lucide-react';
import { useLocale, useTranslations } from 'use-intl';
import { type RelayLog, type ChannelAttempt, useLogDetailStream, useLogRequestBody, useLogResponseBody, useStopAttempt } from '@/api/endpoints/log';
import { getModelIcon, getSafeBrandColor } from '@/lib/model-icons';
import { useTheme } from '@/provider/theme-context';
import { EASING, REDUCED_MOTION_TRANSITION } from '@/lib/animations/fluid-transitions';
import { formatDuration } from './format';
import { useLiveLogDuration } from './use-live-duration';
import { LogBodyContent } from './Body';
import { LogDebugBodyPanel } from './DebugBody';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';
import { CopyIconButton } from '@/components/common/CopyButton';
import { ExtensionBoundary, ExtensionSlot, LogAttemptExtensionDecisionView } from '@/extensions';
import { ExtensionRegion } from '@/extensions/boundary';
import { LogRequestExtensionDecisionView } from '@/extensions/declarative';
import { useDryRunIntentStore } from '@/extensions/dryrun-intent';
import { useNavStore } from '@/components/modules/navbar';
import {
    MorphingDialog,
    MorphingDialogTrigger,
    MorphingDialogContainer,
    MorphingDialogContent,
    MorphingDialogClose,
    MorphingDialogTitle,
    MorphingDialogDescription,
} from '@/components/ui/morphing-dialog';
import { useMorphingDialog } from '@/components/ui/morphing-dialog-context';
import { Tabs, TabsList, TabsTrigger } from '@/components/animate-ui/components/animate/tabs';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/animate-ui/components/animate/tooltip';

/**
 * 时间与数值格式统一交给调用方传入的界面 locale。
 * 改前这里固定 'zh-CN'，英文界面下时间与数字仍按中文区域渲染。
 */
function formatTime(timestamp: number, locale: string): string {
    const date = new Date(timestamp * 1000);
    return date.toLocaleTimeString(locale, {
        hour: '2-digit',
        minute: '2-digit',
        second: '2-digit',
        hour12: false,
    });
}

/** 尝试的服务端开始时刻（Unix 毫秒）；缺失、零值或非法值显示占位符。 */
function formatAttemptStartedAt(timestampMs: number | undefined, locale: string): string {
    const placeholder = '--:--:--.---';
    if (timestampMs === undefined || !Number.isFinite(timestampMs) || timestampMs === 0) return placeholder;
    const date = new Date(timestampMs);
    if (Number.isNaN(date.getTime())) return placeholder;
    return date.toLocaleTimeString(locale, {
        hour: '2-digit',
        minute: '2-digit',
        second: '2-digit',
        fractionalSecondDigits: 3,
        hour12: false,
    });
}

function formatRateMultiplier(rate: number, locale: string): string {
    return rate >= 0 ? rate.toLocaleString(locale, { maximumFractionDigits: 4 }) : '';
}

export function BuiltinLogDetail({ instanceId, children }: { instanceId: string; children: ReactNode }) {
    return (
        <div data-octopus-id="core.log.detail" data-octopus-instance={instanceId} className="flex h-full min-h-0 flex-col gap-3">
            {children}
        </div>
    );
}

function LogReplayDryRunButton({ log }: { log: RelayLog }) {
    const t = useTranslations('log.card');
    const { setIsOpen } = useMorphingDialog();
    const setActiveItem = useNavStore((s) => s.setActiveItem);
    const setIntent = useDryRunIntentStore((s) => s.setIntent);
    const orderedAttempts = sortAttempts(log.attempts ?? []);
    const lastAttempt = orderedAttempts.length > 0 ? orderedAttempts[orderedAttempts.length - 1] : undefined;
    const extensionId =
        lastAttempt?.extension_decision?.extension_id
        ?? [...orderedAttempts].reverse().find((attempt) => attempt.extension_decision?.extension_id)?.extension_decision?.extension_id
        ?? undefined;

    return (
        <Tooltip side="top" sideOffset={6}>
            <TooltipTrigger asChild>
                <Button
                    type="button"
                    variant="ghost"
                    aria-label={t('replayInDryRun')}
                    size="sm"
                    className="size-9 rounded-lg text-xs text-muted-foreground hover:bg-muted hover:text-foreground md:h-8 md:w-auto"
                    onClick={() => {
                        setIntent({
                            requestId: log.id,
                            attemptIndex: lastAttempt ? getAttemptOrder(lastAttempt) : 0,
                            protocol: log.client_protocol || undefined,
                            requestModel: log.request_model_name || undefined,
                            channelId: log.channel > 0 ? log.channel : undefined,
                            extensionId,
                        });
                        setIsOpen(false);
                        setActiveItem('extensions');
                    }}
                >
                    <FlaskConical className="size-4 md:size-3.5" aria-hidden="true" />
                    <span className="hidden md:@min-[26rem]/replay:inline">{t('dryRunExtension')}</span>
                </Button>
            </TooltipTrigger>
            <TooltipContent>{t('replayInDryRun')}</TooltipContent>
        </Tooltip>
    );
}

export interface LogBodyBoundaryProps {
    log: RelayLog;
    children: ReactNode;
    mode: 'regular' | 'raw';
    attemptIndex?: number;
}

export function BuiltinLogBody({ children }: LogBodyBoundaryProps) {
    return <>{children}</>;
}

function LogBodyBoundary({ kind, ...props }: LogBodyBoundaryProps & { kind: 'request' | 'response' }) {
    return <ExtensionBoundary id={`core.log.${kind}`} instanceId={`${props.log.id}:${props.mode}:${props.attemptIndex ?? 'final'}`} wrapElement wrapperClassName="contents" defaultComponent={BuiltinLogBody} componentProps={props} />;
}

function ExtendedLogDebugBodyPanel(props: React.ComponentProps<typeof LogDebugBodyPanel>) {
    return <LogBodyBoundary kind={props.kind} log={props.log} mode="raw" attemptIndex={getAttemptOrder(props.attempt)}><LogDebugBodyPanel {...props} /></LogBodyBoundary>;
}

function formatCacheRate(cachedTokens: number | undefined, inputTokens: number, locale: string): string {
    if (cachedTokens === undefined || inputTokens <= 0) return '—';
    return `${((cachedTokens / inputTokens) * 100).toLocaleString(locale, { maximumFractionDigits: 2 })}%`;
}

function formatOutputSpeed(
    outputTokens: number,
    totalTime: number,
    firstTokenTime: number,
    locale: string,
    perSecondUnit: string,
): string {
    const generationTime = totalTime - firstTokenTime;
    // A short post-first-token window can be dominated by upstream buffering.
    if (!Number.isFinite(generationTime) || !Number.isFinite(outputTokens)
        || firstTokenTime <= 0 || generationTime < 1000 || outputTokens <= 1) return '—';
    const value = (((outputTokens - 1) * 1000) / generationTime).toLocaleString(locale, { maximumFractionDigits: 2 });
    return `${value} ${perSecondUnit}`;
}
function getAttemptOrder(attempt: ChannelAttempt): number {
    const order = attempt.attempt_index ?? attempt.attempt_num;
    return Number.isFinite(order) ? order : Number.MAX_SAFE_INTEGER;
}

function getAttemptDisplayNumber(attempt: ChannelAttempt): number {
    const order = getAttemptOrder(attempt);
    return attempt.attempt_index !== undefined && attempt.attempt_num > attempt.attempt_index ? order + 1 : order;
}

function sortAttempts(attempts: ChannelAttempt[]): ChannelAttempt[] {
    return attempts
        .map((attempt, index) => ({ attempt, index }))
        .sort((a, b) => getAttemptOrder(a.attempt) - getAttemptOrder(b.attempt) || a.index - b.index)
        .map(({ attempt }) => attempt);
}
type AttemptStatusTranslationKey = 'running' | 'success' | 'canceled' | 'circuitBreak' | 'skipped' | 'failed';

function getAttemptStatusLabelKey(status: ChannelAttempt['status']): AttemptStatusTranslationKey {
    switch (status) {
        case 'running': return 'running';
        case 'success': return 'success';
        case 'canceled': return 'canceled';
        case 'circuit_break': return 'circuitBreak';
        case 'skipped': return 'skipped';
        default: return 'failed';
    }
}

function getAttemptStatusClass(status: ChannelAttempt['status']): string {
    switch (status) {
        case 'success': return 'bg-primary/15 text-primary';
        case 'running': return 'bg-secondary text-secondary-foreground';
        case 'canceled': return 'bg-amber-500/15 text-amber-700 dark:text-amber-300';
        case 'circuit_break': return 'bg-orange-500/15 text-orange-700 dark:text-orange-300';
        case 'skipped': return 'bg-muted text-muted-foreground';
        default: return 'bg-destructive/15 text-destructive';
    }
}

function UpstreamStatusBadge({ code }: { code?: number }) {
    const t = useTranslations('log.card');
    if (code === undefined || !(code > 0)) return null;

    const label = t('upstreamStatus', { code });
    const isWarning = code === 429 || code === 499;
    return (
        <Badge
            variant="outline"
            className={cn(
                'shrink-0 text-[10px] tabular-nums',
                isWarning
                    ? 'border-amber-500/40 text-amber-600 dark:text-amber-400'
                    : 'border-destructive/40 text-destructive',
            )}
            aria-label={label}
        >
            {label}
        </Badge>
    );
}


function ModelMismatchBadge({ log }: { log: RelayLog }) {
    const t = useTranslations('log.card');
    const upstream = log.upstream_model_name;
    const response = log.response_model_name;
    if (!upstream || !response || upstream === response) return null;

    const details = t('modelMismatchDetails', { upstream, response });
    return (
        <Tooltip>
            <TooltipTrigger asChild>
                <Badge
                    variant="outline"
                    className="shrink-0 cursor-help border-amber-500/40 text-[10px] text-amber-600 dark:text-amber-400"
                    aria-label={details}
                >
                    {t('modelMismatch')}
                </Badge>
            </TooltipTrigger>
            <TooltipContent
                data-scrollable-tooltip
                className="w-[min(22rem,calc(100vw-2rem))] min-w-0 rounded-2xl border border-border bg-popover p-2 text-popover-foreground shadow-md"
            >
                <div className="scrollbar flex max-h-[calc(50dvh-3rem-var(--safe-area-top)-var(--safe-area-bottom))] flex-col gap-1 overflow-y-auto overscroll-contain">
                    <div className="flex min-w-0 flex-col gap-0.5 rounded-md px-2 py-1.5">
                        <span className="text-[10px] text-muted-foreground">{t('upstreamRequestModel')}</span>
                        <span className="min-w-0 break-words text-xs font-semibold text-foreground">{upstream}</span>
                    </div>
                    <div className="flex justify-center py-0.5">
                        <ArrowDown className="size-3 text-muted-foreground/30" />
                    </div>
                    <div className="flex min-w-0 flex-col gap-0.5 rounded-md px-2 py-1.5">
                        <span className="text-[10px] text-muted-foreground">{t('responseReturnedModel')}</span>
                        <span className="min-w-0 break-words text-xs font-semibold text-foreground">{response}</span>
                    </div>
                </div>
            </TooltipContent>
        </Tooltip>
    );
}

function ChannelKeyLabel({ attempt, nameOnly = false }: { attempt: ChannelAttempt | undefined; nameOnly?: boolean }) {
    const t = useTranslations('log.card');
    const id = attempt?.channel_key_id ?? 0;
    if (!(id > 0)) return null;

    const remark = attempt?.channel_key_remark?.trim() ?? '';
    if (nameOnly) {
        if (!remark) return null;
        return (
            <span className="min-w-0 max-w-full whitespace-normal break-words text-[11px] text-muted-foreground" title={remark}>
                {remark}
            </span>
        );
    }
    const keyLabel = t('attemptKey', { id });
    const label = remark ? `${keyLabel} · ${remark}` : keyLabel;
    return (
        <span className="min-w-0 max-w-full whitespace-normal break-words text-[11px] text-muted-foreground" title={label}>
            {label}
        </span>
    );
}

interface RetryBadgeWithTooltipProps {
    channelName: string;
    brandColor: string;
    rateMultiplier: number;
    attempts: ChannelAttempt[];
}

function RetryBadgeWithTooltip({ channelName, brandColor, rateMultiplier, attempts }: RetryBadgeWithTooltipProps) {
    const t = useTranslations('log.card');
    const statusT = useTranslations('log.status');
    const locale = useLocale();

    return (
        <Tooltip>
            <TooltipTrigger asChild>
                <Badge
                    variant="secondary"
                    className="min-w-0 max-w-full shrink-0 cursor-help whitespace-normal px-1.5 py-0 text-xs"
                    style={{ backgroundColor: `${brandColor}15`, color: brandColor }}
                >
                    <RotateCw className="mr-1 size-3 shrink-0 translate-y-px opacity-80" />
                    <span className="min-w-0 break-words">{channelName}</span>
                    {formatRateMultiplier(rateMultiplier, locale) && (
                        <span className="ml-1 shrink-0 opacity-80">x{formatRateMultiplier(rateMultiplier, locale)}</span>
                    )}
                </Badge>
            </TooltipTrigger>
            <TooltipContent
                data-scrollable-tooltip
                data-attempt-state={attempts.map((attempt) => `${getAttemptOrder(attempt)}:${attempt.channel_id}:${attempt.status}:${attempt.duration}:${attempt.upstream_status_code ?? ''}:${attempt.msg ?? ''}`).join('|')}
                className="w-[min(22rem,calc(100vw-2rem))] min-w-0 rounded-2xl border border-border bg-popover p-2 text-popover-foreground shadow-md"
            >
                <div className="scrollbar flex max-h-[calc(50dvh-3rem-var(--safe-area-top)-var(--safe-area-bottom))] flex-col gap-1 overflow-y-auto overscroll-contain">
                    {attempts.map((attempt, idx) => (
                        <div key={idx} className="flex w-full flex-col">
                            <div className="flex min-w-0 items-center gap-2 rounded-md px-2 py-1.5 transition-colors hover:bg-muted/50">
                                <Badge className={cn("h-5 shrink-0 border-0 px-1.5 text-[10px] font-bold uppercase shadow-none", getAttemptStatusClass(attempt.status))}>
                                    {statusT(getAttemptStatusLabelKey(attempt.status))}
                                </Badge>
                                <div className="flex min-w-0 flex-1 flex-col">
                                    <span className="truncate text-xs font-semibold text-foreground">
                                        {attempt.channel_name}
                                        {formatRateMultiplier(attempt.rate_multiplier, locale) && (
                                            <span className="ml-1 font-normal opacity-80">({t('rateMultiplier')} {formatRateMultiplier(attempt.rate_multiplier, locale)})</span>
                                        )}
                                    </span>
                                    <ChannelKeyLabel attempt={attempt} />
                                    <div className="flex min-w-0 flex-wrap items-center gap-x-1 gap-y-1 text-[10px] tabular-nums text-muted-foreground">
                                        <span className="min-w-0 break-words">{attempt.model_name} • {formatDuration(attempt.duration)} •{' '}
                                            <span className="shrink-0 whitespace-nowrap tabular-nums">{formatAttemptStartedAt(attempt.started_at_ms, locale)}</span>
                                        </span>
                                        {(attempt.status === 'failed' || attempt.status === 'canceled') && <UpstreamStatusBadge code={attempt.upstream_status_code} />}
                                    </div>
                                </div>
                            </div>
                            {idx < attempts.length - 1 && (
                                <div className="flex justify-center py-0.5">
                                    <ArrowDown className="size-3 text-muted-foreground/30" />
                                </div>
                            )}
                        </div>
                    ))}
                </div>
            </TooltipContent>
        </Tooltip>
    );
}


function LogMetrics({ log, brandColor, totalTime = log.use_time, collapsibleMobile = false }: { log: RelayLog; brandColor: string; totalTime?: number; collapsibleMobile?: boolean }) {
    const t = useTranslations('log.card');
    const locale = useLocale();
    const shouldReduceMotion = useReducedMotion() ?? false;
    const [mobileExpanded, setMobileExpanded] = useState(false);
    const requestAPIKeyName = log.request_api_key_name?.trim() ?? '';
    const timeLabel = formatTime(log.time, locale);
    const isActive = log.state === 'running' || log.state === 'committed';
    const firstTokenDuration = isActive && log.ftut <= 0 ? '—' : formatDuration(log.ftut);
    const totalDuration = formatDuration(totalTime);
    const firstTokenLabel = `${t('firstTokenTime')}: ${firstTokenDuration}`;
    const totalTimeLabel = `${t('totalTime')}: ${totalDuration}`;
    const speedLabel = `${t('outputSpeed')}: ${formatOutputSpeed(log.output_tokens, totalTime, log.ftut, locale, t('tokensPerSecondUnit'))}`;
    const cacheRateLabel = `${t('cacheRate')}: ${formatCacheRate(log.cached_tokens, log.input_tokens, locale)}`;
    const costValue = Number(log.cost).toFixed(6);
    const costLabel = `${t('cost')}: ${costValue}`;
    const rateLabel = `x${formatRateMultiplier(log.rate_multiplier, locale)}`;

    const metricsGrid = (
        <div className={cn(
            'grid w-full grid-cols-2 gap-x-3 gap-y-2 text-xs leading-5 text-muted-foreground sm:grid-cols-3 lg:grid-cols-5 [&_svg]:translate-y-px',
            collapsibleMobile ? 'mt-2 border-t border-border/70 pt-2 md:mt-0 md:border-t-0 md:pt-0' : '',
        )}>
            <div className="flex min-w-0 items-center gap-1.5">
                <Clock className="size-3.5 shrink-0" style={{ color: brandColor }} />
                <span className="min-w-0 truncate tabular-nums" title={timeLabel}>{timeLabel}</span>
            </div>
            {requestAPIKeyName && (
                <div className="flex min-w-0 items-center gap-1.5">
                    <KeyRound className="size-3.5 shrink-0 text-amber-600 dark:text-amber-400" />
                    <span className="min-w-0 truncate" title={requestAPIKeyName}>{requestAPIKeyName}</span>
                </div>
            )}
            <div className="flex min-w-0 items-center gap-1.5">
                <Zap className="size-3.5 shrink-0 text-amber-600 dark:text-amber-400" />
                <span className="min-w-0 truncate" title={firstTokenLabel}>{firstTokenLabel}</span>
            </div>
            <div className="flex min-w-0 items-center gap-1.5">
                <Cpu className="size-3.5 shrink-0 text-sky-600 dark:text-sky-400" />
                <span className="min-w-0 truncate" title={totalTimeLabel}>{totalTimeLabel}</span>
            </div>
            <div className="flex min-w-0 items-center gap-1.5">
                <Gauge className="size-3.5 shrink-0 text-rose-600 dark:text-rose-400" />
                <span className="min-w-0 truncate" title={speedLabel}>{speedLabel}</span>
            </div>
            <div className="flex min-w-0 items-center gap-1.5">
                <ArrowDownToLine className="size-3.5 shrink-0 text-cyan-600 dark:text-cyan-400" />
                <span className="min-w-0 truncate" title={cacheRateLabel}>{cacheRateLabel}</span>
            </div>
            {log.channel > 0 && log.rate_multiplier >= 0 && (
                <div className="flex min-w-0 items-center gap-1.5">
                    <span className="min-w-0 truncate" title={rateLabel}>{t('rateMultiplier')}: {rateLabel}</span>
                </div>
            )}
            <div className="flex min-w-0 items-center gap-1.5">
                <DollarSign className="size-3.5 shrink-0 text-emerald-600 dark:text-emerald-400" />
                <span className="min-w-0 truncate font-medium text-emerald-600 dark:text-emerald-400" title={costLabel}>{costLabel}</span>
            </div>
            {log.attempts?.some((attempt) => attempt.sticky) && <Pin className="size-3.5 shrink-0 text-amber-600 dark:text-amber-400" />}
        </div>
    );

    if (!collapsibleMobile) {
        return <div className="mt-auto w-full shrink-0 pt-4">{metricsGrid}</div>;
    }

    return (
        <div className="mt-auto w-full shrink-0 rounded-xl border border-border/70 bg-muted/40 px-3 py-2 md:rounded-none md:border-0 md:bg-transparent md:px-0 md:py-0 md:pt-2">
            <button
                type="button"
                aria-expanded={mobileExpanded}
                onClick={() => setMobileExpanded((expanded) => !expanded)}
                className="action-row flex w-full items-center justify-between gap-2 text-left text-xs text-muted-foreground focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring md:hidden"
            >
                <span className="flex min-w-0 items-center gap-2.5 truncate tabular-nums">
                    <span className="inline-flex shrink-0 items-center gap-1">
                        <Cpu className="size-3.5 text-blue-500" aria-hidden="true" />
                        {totalDuration}
                    </span>
                    <span className="inline-flex shrink-0 items-center gap-1">
                        <Zap className="size-3.5 text-amber-500" aria-hidden="true" />
                        {firstTokenDuration}
                    </span>
                    <span className="inline-flex min-w-0 items-center gap-0.5 truncate font-medium text-emerald-600 dark:text-emerald-400">
                        <DollarSign className="size-3.5 shrink-0 text-emerald-500" aria-hidden="true" />
                        {costValue}
                    </span>
                </span>
                <span className="inline-flex shrink-0 items-center gap-1 text-[11px] font-medium text-foreground/80">
                    {t(mobileExpanded ? 'collapseMetrics' : 'expandMetrics')}
                    <ChevronDown className={cn('size-3.5 transition-transform motion-reduce:transition-none', mobileExpanded && 'rotate-180')} aria-hidden="true" />
                </span>
            </button>
            <AnimatePresence initial={false}>
                {mobileExpanded && (
                    <motion.div
                        key="mobile-metrics"
                        initial={shouldReduceMotion ? { opacity: 0 } : { height: 0, opacity: 0, filter: 'blur(4px)' }}
                        animate={shouldReduceMotion ? { opacity: 1 } : { height: 'auto', opacity: 1, filter: 'blur(0px)' }}
                        exit={shouldReduceMotion ? { opacity: 0 } : { height: 0, opacity: 0, filter: 'blur(4px)' }}
                        transition={shouldReduceMotion ? REDUCED_MOTION_TRANSITION : { duration: 0.24, ease: EASING.easeOutCubic }}
                        className="overflow-hidden md:hidden"
                    >
                        {metricsGrid}
                    </motion.div>
                )}
            </AnimatePresence>
            <div className="hidden md:block">
                {metricsGrid}
            </div>
        </div>
    );
}

const NARROW_MEDIA_QUERY = '(max-width: 767px)';

function subscribeNarrowViewport(callback: () => void): () => void {
    if (typeof window === 'undefined') return () => {};
    const mql = window.matchMedia(NARROW_MEDIA_QUERY);
    mql.addEventListener('change', callback);
    return () => mql.removeEventListener('change', callback);
}

function getNarrowViewportSnapshot(): boolean {
    if (typeof window === 'undefined') return false;
    return window.matchMedia(NARROW_MEDIA_QUERY).matches;
}

function useIsNarrowViewport(): boolean {
    return useSyncExternalStore(subscribeNarrowViewport, getNarrowViewportSnapshot, () => false);
}

interface AttemptPillStripProps {
    attempts: ChannelAttempt[];
    selectedAttempt: ChannelAttempt | undefined;
    onSelect: (attemptIndex: number) => void;
    /** 仅展示有效尝试（原始报文模式下过滤 skipped / circuit_break）。 */
    debugOnly?: boolean;
}

/**
 * 紧凑的横向尝试选择条：打开时默认滚动到最右侧（最新/最终尝试），
 * 手动点击切换后也将当前胶囊滚入视野。
 */
function AttemptPillStrip({ attempts, selectedAttempt, onSelect, debugOnly = false }: AttemptPillStripProps) {
    const t = useTranslations('log.card');
    const statusT = useTranslations('log.status');
    const shouldReduceMotion = useReducedMotion() ?? false;
    const containerRef = useRef<HTMLDivElement | null>(null);
    const hasInitialScrolledRef = useRef(false);

    const visibleAttempts = useMemo(
        () => (debugOnly ? attempts.filter((attempt) => attempt.status !== 'skipped' && attempt.status !== 'circuit_break') : attempts),
        [attempts, debugOnly],
    );
    const selectedOrder = selectedAttempt ? getAttemptOrder(selectedAttempt) : null;

    useEffect(() => {
        const container = containerRef.current;
        if (!container || visibleAttempts.length === 0) return;
        const scrollToEnd = () => {
            container.scrollLeft = container.scrollWidth;
        };
        if (!hasInitialScrolledRef.current) {
            hasInitialScrolledRef.current = true;
            scrollToEnd();
            const frame = requestAnimationFrame(scrollToEnd);
            return () => cancelAnimationFrame(frame);
        }
        const frame = requestAnimationFrame(() => {
            const activeButton = container.querySelector<HTMLElement>('[aria-pressed="true"]');
            activeButton?.scrollIntoView({ behavior: shouldReduceMotion ? 'auto' : 'smooth', block: 'nearest', inline: 'nearest' });
        });
        return () => cancelAnimationFrame(frame);
    }, [selectedOrder, shouldReduceMotion, visibleAttempts.length]);

    useEffect(() => {
        const container = containerRef.current;
        if (!container) return;
        const handleWheel = (event: WheelEvent) => {
            if (container.scrollWidth <= container.clientWidth) return;
            if (event.deltaY === 0 || Math.abs(event.deltaY) <= Math.abs(event.deltaX)) return;
            event.preventDefault();
            container.scrollLeft += event.deltaY;
        };
        container.addEventListener('wheel', handleWheel, { passive: false });
        return () => container.removeEventListener('wheel', handleWheel);
    }, [visibleAttempts.length]);

    if (visibleAttempts.length === 0) return null;

    return (
        <div
            ref={containerRef}
            role="group"
            aria-label={t('attemptHistory')}
            className="scrollbar flex shrink-0 items-center gap-1.5 overflow-x-auto px-1 py-1"
        >
            {visibleAttempts.map((attempt, index) => {
                const attemptIndex = getAttemptOrder(attempt);
                const selected = selectedOrder !== null && attemptIndex === selectedOrder;
                const displayNumber = getAttemptDisplayNumber(attempt);
                const showHttp = (attempt.status === 'failed' || attempt.status === 'canceled')
                    && attempt.upstream_status_code !== undefined
                    && attempt.upstream_status_code > 0;
                const keyRemark = attempt.channel_key_remark?.trim();
                const keyText = (attempt.channel_key_id ?? 0) > 0
                    ? (keyRemark || t('attemptKey', { id: attempt.channel_key_id! }))
                    : '';

                return (
                    <button
                        key={`${attemptIndex}-${index}`}
                        type="button"
                        aria-pressed={selected}
                        onClick={() => onSelect(attemptIndex)}
                        className={cn(
                            'pressable inline-flex shrink-0 items-center gap-1.5 rounded-full border px-2.5 py-1 text-[11px] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring',
                            selected
                                ? 'border-primary/40 bg-primary/10 font-medium text-foreground ring-1 ring-primary/20'
                                : 'border-border bg-muted/50 text-muted-foreground hover:bg-muted hover:text-foreground',
                        )}
                    >
                        <span className="font-mono text-[10px]">#{displayNumber}</span>
                        <Badge className={cn('h-4 shrink-0 border-0 px-1.5 text-[10px] font-bold uppercase shadow-none', getAttemptStatusClass(attempt.status))}>
                            {statusT(getAttemptStatusLabelKey(attempt.status))}
                        </Badge>
                        {showHttp && (
                            <span className="shrink-0 font-mono text-[10px] tabular-nums text-destructive">
                                HTTP {attempt.upstream_status_code}
                            </span>
                        )}
                        <span className="shrink-0">{attempt.channel_name}</span>
                        {visibleAttempts.length === 1 && keyText && (
                            <span className="shrink-0 text-muted-foreground">· {keyText}</span>
                        )}
                        {attempt.duration > 0 && (
                            <span className="shrink-0 tabular-nums text-muted-foreground">· {formatDuration(attempt.duration)}</span>
                        )}
                    </button>
                );
            })}
        </div>
    );
}


function LiveOverviewDetails({ log, brandColor }: { log: RelayLog; brandColor: string }) {
    const t = useTranslations('log.card');
    const statusT = useTranslations('log.status');
    const locale = useLocale();
    const isMobile = useIsNarrowViewport();
    const shouldReduceMotion = useReducedMotion() ?? false;
    const { isOpen } = useMorphingDialog();
    const detail = useLogDetailStream(log.id, log.state, isOpen);
    const stopAttempt = useStopAttempt();
    const [stopError, setStopError] = useState<string | null>(null);
    const [selectedAttemptIndex, setSelectedAttemptIndex] = useState<number | null>(null);
    const manualAttemptSelectionRef = useRef(false);
    const [requestExpanded, setRequestExpanded] = useState(false);
    const [viewMode, setViewMode] = useState<'normal' | 'raw'>('normal');
    const [mobileNormalTab, setMobileNormalTab] = useState<'response' | 'request' | 'attempts'>('response');
    const [mobileRawTab, setMobileRawTab] = useState<'request' | 'response'>('response');
    const [wasOpen, setWasOpen] = useState(isOpen);
    if (wasOpen !== isOpen) {
        setWasOpen(isOpen);
        if (!isOpen) {
            if (viewMode !== 'normal') setViewMode('normal');
            if (mobileNormalTab !== 'response') setMobileNormalTab('response');
            if (mobileRawTab !== 'response') setMobileRawTab('response');
            if (requestExpanded) setRequestExpanded(false);
        }
    }
    const isActive = log.state === 'running' || log.state === 'committed';
    const liveDuration = useLiveLogDuration(log);

    const attempts = useMemo(
        () => sortAttempts(!isActive && log.attempts?.length ? log.attempts : detail.attempts.length > 0 ? detail.attempts : (log.attempts ?? [])),
        [detail.attempts, isActive, log.attempts],
    );
    const finalActualAttempt = useMemo(() => {
        for (let index = attempts.length - 1; index >= 0; index--) {
            const attempt = attempts[index];
            if (attempt.status !== 'skipped' && attempt.status !== 'circuit_break') return attempt;
        }
        return undefined;
    }, [attempts]);
    const runningAttempt = detail.runningAttempt ?? attempts.find((attempt) => attempt.status === 'running');

    useEffect(() => {
        if (!isOpen) {
            manualAttemptSelectionRef.current = false;
            return;
        }
        setSelectedAttemptIndex((current) => {
            const currentAttempt = current === null
                ? undefined
                : attempts.find((attempt) => getAttemptOrder(attempt) === current);
            if (manualAttemptSelectionRef.current && currentAttempt) return current;
            const lastSuccessfulAttempt = [...attempts].reverse().find((attempt) => attempt.status === 'success');
            const preferredAttempt = lastSuccessfulAttempt ?? finalActualAttempt ?? attempts[attempts.length - 1];
            return preferredAttempt ? getAttemptOrder(preferredAttempt) : null;
        });
    }, [attempts, finalActualAttempt, isOpen]);

    const selectedAttempt = attempts.find((attempt) => getAttemptOrder(attempt) === selectedAttemptIndex) ?? finalActualAttempt ?? attempts[attempts.length - 1];
    const hasDebugAttempts = Boolean(log.debug_enabled && attempts.some((attempt) => attempt.status !== 'skipped' && attempt.status !== 'circuit_break'));
    const debugAttempt = selectedAttempt && selectedAttempt.status !== 'skipped' && selectedAttempt.status !== 'circuit_break'
        ? selectedAttempt
        : finalActualAttempt;
    const isRawMode = viewMode === 'raw' && hasDebugAttempts && Boolean(debugAttempt);

    const selectedIsSuccessful = selectedAttempt?.status === 'success';
    const selectedIsCommitted = selectedAttempt?.status === 'running' && (detail.isCommitted || log.state === 'committed');
    const selectedIsFinalAttempt = selectedAttempt !== undefined && selectedAttempt === finalActualAttempt;
    const selectedHasFinalFailure = selectedIsFinalAttempt && (log.state === 'failed' || log.state === 'canceled');
    const canShowFinalResponse = selectedAttempt ? selectedIsSuccessful || selectedIsCommitted || selectedHasFinalFailure : detail.isCommitted || log.state === 'success' || log.state === 'committed';
    const shouldLoadRequestBody = isOpen && !isRawMode && (isMobile ? mobileNormalTab === 'request' : requestExpanded);
    const shouldLoadResponseBody = isOpen && !isRawMode && canShowFinalResponse && (!isMobile || mobileNormalTab === 'response');
    const requestBody = useLogRequestBody(log.id, log.started_at, shouldLoadRequestBody);
    const responseBody = useLogResponseBody(log.id, log.started_at, shouldLoadResponseBody);
    const requestContent = requestBody.data?.content ?? log.request_content;
    const responseContent = responseBody.data?.content ?? log.response_content;
    const requestTruncated = requestBody.data?.truncated ?? log.request_content_truncated;
    const responseTruncated = responseBody.data?.truncated ?? log.response_content_truncated;
    const responsePreview = responseBody.data?.preview ?? log.response_content_preview;
    // 正文保存元数据只在响应侧提供；正在输出的响应不提供复制/下载，避免导出尚未定稿的内容。
    const storedResponseLabel = isActive ? undefined : `octopus-log-${log.id}-response`;
    const refetchResponseBody = responseBody.refetch;
    const previousResponseReadyRef = useRef(false);
    const previousLogStateRef = useRef(log.state);
    useEffect(() => {
        const previousState = previousLogStateRef.current;
        previousLogStateRef.current = log.state;
        const responseReady = shouldLoadResponseBody;
        if (!responseReady) {
            previousResponseReadyRef.current = false;
            return;
        }
        const becameReady = !previousResponseReadyRef.current;
        const becameTerminal = previousState !== log.state
            && (log.state === 'success' || log.state === 'failed' || log.state === 'canceled');
        previousResponseReadyRef.current = true;
        if (becameReady || becameTerminal) {
            void refetchResponseBody();
        }
    }, [log.state, refetchResponseBody, shouldLoadResponseBody]);
    const responseLoading = responseBody.isLoading || (responseBody.isFetching && !responseContent);

    const handleStop = async () => {
        if (!runningAttempt) return;
        setStopError(null);
        try {
            await stopAttempt.mutateAsync({ requestId: log.id, attemptIndex: runningAttempt.attempt_index ?? runningAttempt.attempt_num });
        } catch (cause) {
            setStopError(cause instanceof Error ? cause.message : t('stopFailed'));
        }
    };
    const handleAttemptSelect = (attemptIndex: number) => {
        manualAttemptSelectionRef.current = true;
        setSelectedAttemptIndex(attemptIndex);
    };
    const handleRequestToggle = () => {
        setRequestExpanded((expanded) => !expanded);
    };

    const selectedError = selectedAttempt && selectedAttempt.status !== 'success'
        ? selectedAttempt.msg || (selectedIsFinalAttempt ? log.error : undefined)
        : undefined;

    const showTopControlBar = hasDebugAttempts || Boolean(runningAttempt);

    const attemptMetaBar = selectedAttempt ? (
        <div className="flex shrink-0 flex-wrap items-center gap-x-2.5 gap-y-1 border-b border-border/70 px-3 py-2 text-xs md:px-4 md:py-2.5">
            <span className="shrink-0 font-mono text-muted-foreground">{t('attemptNumber', { number: getAttemptDisplayNumber(selectedAttempt) })}</span>
            {isMobile && (
                <>
                    <Badge className={cn('shrink-0 border-0 px-1.5 text-[10px] font-bold uppercase', getAttemptStatusClass(selectedAttempt.status))}>
                        {statusT(getAttemptStatusLabelKey(selectedAttempt.status))}
                    </Badge>
                    {(selectedAttempt.status === 'failed' || selectedAttempt.status === 'canceled') && (
                        <UpstreamStatusBadge code={selectedAttempt.upstream_status_code} />
                    )}
                </>
            )}
            <ChannelKeyLabel attempt={selectedAttempt} />
            {selectedAttempt.model_name && <span className="min-w-0 max-w-full break-words text-muted-foreground">{selectedAttempt.model_name}</span>}
            {selectedAttempt.rate_multiplier >= 0 && <span className="shrink-0 text-muted-foreground">x{formatRateMultiplier(selectedAttempt.rate_multiplier, locale)}</span>}
            {selectedAttempt.duration > 0 && <span className="shrink-0 tabular-nums text-muted-foreground">{formatDuration(selectedAttempt.duration)}</span>}
            <span className="shrink-0 tabular-nums text-muted-foreground">{formatAttemptStartedAt(selectedAttempt.started_at_ms, locale)}</span>
        </div>
    ) : null;

    const responsePanelBody = (
        <LogBodyBoundary kind="response" log={log} mode="regular" attemptIndex={selectedAttempt ? getAttemptOrder(selectedAttempt) : undefined}>
            {stopError && <p className="border-b border-destructive/20 bg-destructive/5 px-3 py-2 text-xs text-destructive">{stopError}</p>}
            {selectedAttempt ? (
                <div className="flex min-h-full min-w-0 flex-col">
                    {attemptMetaBar}
                    <div className="min-h-0 flex-1">
                        {selectedError && (
                            <div className="relative border-b border-destructive/20 bg-destructive/5 p-3">
                                <CopyIconButton text={selectedError} className="absolute right-2 top-2 rounded-md p-1 text-destructive/60 hover:bg-destructive/10 hover:text-destructive" copyIconClassName="size-4" checkIconClassName="size-4" />
                                <p className="whitespace-pre-wrap wrap-break-word pr-8 text-sm leading-relaxed text-destructive">{selectedError}</p>
                            </div>
                        )}
                        {canShowFinalResponse ? (
                            <div className="min-h-0 flex-1">
                                {responseTruncated && !responsePreview && (
                                    <div className="px-3 pt-3">
                                        <Badge variant="outline" className="border-amber-500/40 text-xs text-amber-600 dark:text-amber-400">{t('truncated')}</Badge>
                                    </div>
                                )}
                                {responseLoading ? (
                                    <div className="flex min-h-32 items-center justify-center"><Loader2 className="size-5 animate-spin motion-reduce:animate-none text-muted-foreground" /></div>
                                ) : responseBody.error && !responseContent && !selectedIsCommitted ? (
                                    <div className="flex min-h-32 items-center justify-center px-4 text-xs text-destructive">{t('detailUnavailable')}</div>
                                ) : (
                                    <LogBodyContent content={responseContent} preview={responsePreview} truncated={responseTruncated} fallbackText={selectedIsCommitted ? t('responseStreaming') : t('noResponseContent')} storedLabel={storedResponseLabel} images={responseBody.data?.images} />
                                )}
                            </div>
                        ) : selectedAttempt.status === 'running' ? (
                            <div className="flex min-h-[8rem] items-center justify-center px-4 text-xs text-muted-foreground">{t('responseStreaming')}</div>
                        ) : (
                            <div className="flex min-h-[8rem] items-center justify-center px-4 text-xs text-muted-foreground">{t('noResponseContent')}</div>
                        )}
                    </div>
                </div>
            ) : (
                <div className="min-h-0 flex-1">
                    {log.error && (
                        <div className="relative border-b border-destructive/20 bg-destructive/5 p-3">
                            <CopyIconButton text={log.error} className="absolute right-2 top-2 rounded-md p-1 text-destructive/60 hover:bg-destructive/10 hover:text-destructive" copyIconClassName="size-4" checkIconClassName="size-4" />
                            <p className="whitespace-pre-wrap wrap-break-word pr-8 text-sm leading-relaxed text-destructive">{log.error}</p>
                        </div>
                    )}
                    <div className="min-h-0 flex-1">
                        <LogBodyContent content={responseContent} preview={responsePreview} truncated={responseTruncated} fallbackText={isActive ? t('responseStreaming') : t('noResponseContent')} storedLabel={storedResponseLabel} images={responseBody.data?.images} />
                    </div>
                </div>
            )}
        </LogBodyBoundary>
    );

    const requestPanelBody = <LogBodyBoundary kind="request" log={log} mode="regular">{requestBody.error && !requestContent ? (
        <div className="flex min-h-32 items-center justify-center px-4 py-6 text-xs text-destructive">{t('detailUnavailable')}</div>
    ) : (
        <LogBodyContent content={requestContent} fallbackText={t('noRequestContent')} storedLabel={`octopus-log-${log.id}-request`} />
    )}</LogBodyBoundary>;

    const renderAttemptsList = (switchToResponseOnSelect: boolean) => (
        attempts.length > 0 ? (
            <div className="flex flex-col gap-2">
                {attempts.map((attempt, index) => {
                    const attemptIndex = getAttemptOrder(attempt);
                    const selected = selectedAttempt !== undefined && attemptIndex === getAttemptOrder(selectedAttempt);
                    return (
                        <button
                            key={`${attemptIndex}-${index}`}
                            type="button"
                            aria-pressed={selected}
                            onClick={() => {
                                handleAttemptSelect(attemptIndex);
                                if (switchToResponseOnSelect) setMobileNormalTab('response');
                            }}
                            className={cn(
                                'action-row flex w-full min-w-0 flex-col gap-1.5 rounded-xl border p-2.5 text-left text-xs focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring',
                                selected
                                    ? 'border-primary/40 bg-primary/10 ring-1 ring-primary/20'
                                    : attempt.status === 'success'
                                        ? 'border-primary/20 bg-primary/5 hover:border-primary/40'
                                        : attempt.status === 'running'
                                            ? 'border-border/50 bg-secondary/30 hover:border-border'
                                            : 'border-destructive/20 bg-destructive/5 hover:border-destructive/40',
                            )}
                        >
                            <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
                                <span className="shrink-0 font-mono text-[10px] text-muted-foreground">{t('attemptNumber', { number: getAttemptDisplayNumber(attempt) })}</span>
                                <Badge className={cn('shrink-0 border-0 px-1.5 text-[10px] font-bold uppercase', getAttemptStatusClass(attempt.status))}>{statusT(getAttemptStatusLabelKey(attempt.status))}</Badge>
                                {(attempt.status === 'failed' || attempt.status === 'canceled') && <UpstreamStatusBadge code={attempt.upstream_status_code} />}
                                <span className="min-w-0 break-words font-semibold text-foreground">{attempt.channel_name}</span>
                                <ChannelKeyLabel attempt={attempt} />
                                {attempt.sticky && <Pin className="size-3.5 shrink-0 text-amber-500" />}
                                {attempt.status === 'running' && <Loader2 className="size-3.5 shrink-0 animate-spin motion-reduce:animate-none text-muted-foreground" />}
                                {attempt.duration > 0 && <span className="shrink-0 tabular-nums text-muted-foreground">{formatDuration(attempt.duration)}</span>}
                                <span className="shrink-0 tabular-nums text-muted-foreground">{formatAttemptStartedAt(attempt.started_at_ms, locale)}</span>
                            </div>
                            {attempt.model_name && <span className="min-w-0 break-words pl-0.5 text-[11px] text-muted-foreground">{attempt.model_name}</span>}
                            <div className="flex min-w-0 flex-wrap items-baseline gap-x-2 gap-y-1 pl-0.5 text-[11px] text-muted-foreground">
                                {attempt.rate_multiplier >= 0 && <span className="shrink-0">x{formatRateMultiplier(attempt.rate_multiplier, locale)}</span>}
                                {attempt.msg && <span className="min-w-0 basis-full whitespace-pre-wrap break-words text-destructive/90">{attempt.msg}</span>}
                            </div>
                            {attempt.extension_decision && (
                                <LogAttemptExtensionDecisionView decision={attempt.extension_decision} />
                            )}
                            <ExtensionSlot id="log.attempt.detail" context={{ attempt, log }} />
                        </button>
                    );
                })}
            </div>
        ) : isActive ? (
            <div className="flex items-center justify-center gap-2 py-6 text-xs text-muted-foreground"><Loader2 className="size-4 animate-spin motion-reduce:animate-none" />{t('waitingResponse')}</div>
        ) : (
            <div className="flex h-full min-h-24 items-center justify-center text-xs text-muted-foreground">{t('noAttempts')}</div>
        )
    );

    const panelSwapInitial = shouldReduceMotion ? { opacity: 0 } : { opacity: 0, filter: 'blur(6px)' };
    const panelSwapAnimate = shouldReduceMotion ? { opacity: 1 } : { opacity: 1, filter: 'blur(0px)' };
    const panelSwapExit = shouldReduceMotion ? { opacity: 0 } : { opacity: 0, filter: 'blur(6px)' };
    const panelSwapTransition = shouldReduceMotion ? REDUCED_MOTION_TRANSITION : { duration: 0.2, ease: EASING.easeOutCubic };

    return (
        <div className="flex h-full min-h-0 flex-col gap-3 md:gap-4">
            {showTopControlBar && (
                <div className="@container/replay flex shrink-0 flex-wrap items-center gap-2">
                    {hasDebugAttempts && (
                        <Tabs value={isRawMode ? 'raw' : 'normal'} onValueChange={(value) => setViewMode(value as 'normal' | 'raw')}>
                            <TabsList aria-label={t('debug.viewSwitch')} className="h-auto">
                                <TabsTrigger value="normal" className="px-1.5 py-1 text-xs @min-[22rem]/replay:px-2.5">
                                    {t('debug.normalView')}
                                </TabsTrigger>
                                <TabsTrigger value="raw" className="gap-1 px-1.5 py-1 text-xs @min-[22rem]/replay:px-2.5 [&_svg:not([class*='size-'])]:size-3.5">
                                    <Code2 className="size-3.5 shrink-0" aria-hidden="true" />
                                    {t('debug.toggle')}
                                </TabsTrigger>
                            </TabsList>
                        </Tabs>
                    )}
                    <div className="ml-auto flex shrink-0 items-center gap-1">
                        {hasDebugAttempts && <LogReplayDryRunButton log={log} />}
                        {runningAttempt && (
                            <button
                                type="button"
                                onClick={() => void handleStop()}
                                disabled={stopAttempt.isPending}
                                title={t('stopAttempt')}
                                className="pressable inline-flex min-h-9 shrink-0 md:min-h-8 items-center gap-1.5 rounded-lg px-2.5 py-1 text-xs text-destructive enabled:hover:bg-destructive/10 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring disabled:opacity-50"
                            >
                                {stopAttempt.isPending ? <Loader2 className="size-3.5 animate-spin motion-reduce:animate-none" /> : <Square className="size-3.5" />}
                                <span className={hasDebugAttempts ? '@max-[22rem]/replay:sr-only' : undefined}>{t('stopAttempt')}</span>
                            </button>
                        )}
                    </div>
                </div>
            )}

            <AnimatePresence mode={shouldReduceMotion ? 'sync' : 'wait'} initial={false}>
                {isRawMode && debugAttempt ? (
                    <motion.div
                        key="view-raw"
                        initial={panelSwapInitial}
                        animate={panelSwapAnimate}
                        exit={panelSwapExit}
                        transition={panelSwapTransition}
                        className="flex min-h-0 flex-1 flex-col gap-2.5 md:gap-3"
                    >
                        <AttemptPillStrip
                            attempts={attempts}
                            selectedAttempt={debugAttempt}
                            onSelect={handleAttemptSelect}
                            debugOnly
                        />
                        {isMobile ? (
                            <>
                                <Tabs value={mobileRawTab} onValueChange={(value) => setMobileRawTab(value as 'request' | 'response')} className="shrink-0">
                                    <TabsList aria-label={t('debug.kindGroup')} className="grid h-auto w-full grid-cols-2">
                                        <TabsTrigger value="request" className="gap-1.5 py-1.5 text-xs [&_svg:not([class*='size-'])]:size-3.5">
                                            <ArrowUpFromLine className="size-3.5 shrink-0 text-green-500" aria-hidden="true" />
                                            {t('debug.request')}
                                        </TabsTrigger>
                                        <TabsTrigger value="response" className="gap-1.5 py-1.5 text-xs [&_svg:not([class*='size-'])]:size-3.5">
                                            <ArrowDownToLine className="size-3.5 shrink-0 text-purple-500" aria-hidden="true" />
                                            {t('debug.response')}
                                        </TabsTrigger>
                                    </TabsList>
                                </Tabs>
                                <AnimatePresence mode={shouldReduceMotion ? 'sync' : 'wait'} initial={false}>
                                    <motion.div
                                        key={`mobile-raw-${mobileRawTab}`}
                                        initial={panelSwapInitial}
                                        animate={panelSwapAnimate}
                                        exit={panelSwapExit}
                                        transition={panelSwapTransition}
                                        className="flex min-h-0 flex-1 flex-col"
                                    >
                                        <ExtendedLogDebugBodyPanel
                                            log={log}
                                            attempt={debugAttempt}
                                            kind={mobileRawTab}
                                            hideHeader
                                        />
                                    </motion.div>
                                </AnimatePresence>
                            </>
                        ) : (
                            <div className="grid min-h-0 flex-1 grid-cols-2 gap-4 overflow-hidden">
                                <ExtendedLogDebugBodyPanel
                                    log={log}
                                    attempt={debugAttempt}
                                    kind="request"
                                    headerExtra={
                                        <span className="ml-auto shrink-0 font-mono text-[11px] text-muted-foreground">
                                            {t('attemptNumber', { number: getAttemptDisplayNumber(debugAttempt) })}
                                        </span>
                                    }
                                />
                                <ExtendedLogDebugBodyPanel
                                    log={log}
                                    attempt={debugAttempt}
                                    kind="response"
                                    headerExtra={
                                        <>
                                            <Badge className={cn('shrink-0 border-0 px-1.5 text-[10px] font-bold uppercase', getAttemptStatusClass(debugAttempt.status))}>
                                                {statusT(getAttemptStatusLabelKey(debugAttempt.status))}
                                            </Badge>
                                            {(debugAttempt.status === 'failed' || debugAttempt.status === 'canceled') && (
                                                <UpstreamStatusBadge code={debugAttempt.upstream_status_code} />
                                            )}
                                        </>
                                    }
                                />
                            </div>
                        )}
                    </motion.div>
                ) : isMobile ? (
                    <motion.div
                        key="view-normal-mobile"
                        initial={panelSwapInitial}
                        animate={panelSwapAnimate}
                        exit={panelSwapExit}
                        transition={panelSwapTransition}
                        className="flex min-h-0 flex-1 flex-col gap-2.5"
                    >
                        <div className="flex shrink-0 items-center gap-1.5">
                            <Tabs value={mobileNormalTab} onValueChange={(value) => setMobileNormalTab(value as 'response' | 'request' | 'attempts')} className="min-w-0 flex-1">
                                <TabsList aria-label={t('detailTabs')} className="grid h-auto w-full grid-cols-3">
                                    <TabsTrigger value="response" className="px-1 py-1.5 text-xs">
                                        {t('tabResponse')}
                                    </TabsTrigger>
                                    <TabsTrigger value="request" className="px-1 py-1.5 text-xs">
                                        {t('tabRequest')}
                                    </TabsTrigger>
                                    <TabsTrigger value="attempts" className="px-1 py-1.5 text-xs">
                                        {t('tabAttempts', { count: attempts.length })}
                                    </TabsTrigger>
                                </TabsList>
                            </Tabs>
                            {!hasDebugAttempts && <LogReplayDryRunButton log={log} />}
                        </div>

                        <AnimatePresence mode={shouldReduceMotion ? 'sync' : 'wait'} initial={false}>
                            {mobileNormalTab === 'response' && (
                                <motion.div
                                    key="mobile-tab-response"
                                    initial={panelSwapInitial}
                                    animate={panelSwapAnimate}
                                    exit={panelSwapExit}
                                    transition={panelSwapTransition}
                                    className="flex min-h-0 flex-1 flex-col gap-2.5"
                                >
                                    {attempts.length > 1 && (
                                        <AttemptPillStrip
                                            attempts={attempts}
                                            selectedAttempt={selectedAttempt}
                                            onSelect={handleAttemptSelect}
                                        />
                                    )}
                                    <section className="flex min-h-0 flex-1 flex-col overflow-hidden rounded-2xl border border-border bg-muted/30">
                                        <div className="scrollbar min-h-0 flex-1 overflow-auto overscroll-contain">
                                            {responsePanelBody}
                                        </div>
                                    </section>
                                </motion.div>
                            )}

                            {mobileNormalTab === 'request' && (
                                <motion.section
                                    key="mobile-tab-request"
                                    initial={panelSwapInitial}
                                    animate={panelSwapAnimate}
                                    exit={panelSwapExit}
                                    transition={panelSwapTransition}
                                    className="flex min-h-0 flex-1 flex-col overflow-hidden rounded-2xl border border-border bg-muted/30"
                                >
                                    <div className="flex shrink-0 flex-wrap items-center gap-2 border-b border-border bg-muted/50 px-3 py-2">
                                        <Send className="size-3.5 shrink-0 text-green-500" aria-hidden="true" />
                                        <span className="min-w-0 text-xs font-medium text-card-foreground">{t('requestContent')}</span>
                                        {requestTruncated && <Badge variant="outline" className="shrink-0 border-amber-500/40 text-[10px] text-amber-600 dark:text-amber-400">{t('truncated')}</Badge>}
                                        <Badge variant="secondary" className="ml-auto shrink-0 text-[11px]">{log.input_tokens.toLocaleString()} {t('tokens')}</Badge>
                                    </div>
                                    <div className="scrollbar min-h-0 flex-1 overflow-auto overscroll-contain bg-background/20">
                                        {requestPanelBody}
                                    </div>
                                </motion.section>
                            )}

                            {mobileNormalTab === 'attempts' && (
                                <motion.section
                                    key="mobile-tab-attempts"
                                    initial={panelSwapInitial}
                                    animate={panelSwapAnimate}
                                    exit={panelSwapExit}
                                    transition={panelSwapTransition}
                                    className="flex min-h-0 flex-1 flex-col overflow-hidden rounded-2xl border border-border bg-muted/30"
                                >
                                    <div className="scrollbar min-h-0 flex-1 overflow-auto overscroll-contain p-2.5">
                                        {renderAttemptsList(true)}
                                    </div>
                                </motion.section>
                            )}
                        </AnimatePresence>
                    </motion.div>
                ) : (
                    <motion.div
                        key="view-normal-desktop"
                        initial={panelSwapInitial}
                        animate={panelSwapAnimate}
                        exit={panelSwapExit}
                        transition={panelSwapTransition}
                        className="grid min-h-0 flex-1 grid-cols-2 gap-4 overflow-hidden"
                    >
                        <div className="flex min-h-0 flex-1 flex-col overflow-hidden rounded-2xl border border-border bg-muted/30">
                            <section className={cn('flex min-h-0 flex-col overflow-hidden', requestExpanded ? 'hidden' : 'flex-1')}>
                                <div className="flex shrink-0 flex-wrap items-center gap-2 border-b border-border bg-muted/50 px-4 py-3">
                                    <RotateCw className="size-4 shrink-0 text-muted-foreground" />
                                    <span className="min-w-0 text-sm font-medium text-card-foreground">{t('attemptHistory')}</span>
                                    <Badge variant="secondary" className="shrink-0 text-xs">{attempts.length} {t('attempts')}</Badge>
                                </div>
                                <div id={`attempt-history-${log.id}`} className="scrollbar min-h-0 flex-1 overflow-auto p-3">
                                    {renderAttemptsList(false)}
                                </div>
                            </section>

                            <section className={cn('flex min-h-0 flex-col overflow-hidden', requestExpanded ? 'flex-1' : 'shrink-0')}>
                                <div className="@container/replay flex shrink-0 items-center border-t border-border bg-muted/50">
                                    <button
                                        type="button"
                                        aria-expanded={requestExpanded}
                                        aria-label={t('requestContent')}
                                        onClick={handleRequestToggle}
                                        className="action-row flex min-w-0 flex-1 flex-wrap items-center gap-2 px-4 py-3 text-left hover:bg-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
                                    >
                                        <Send className="size-4 shrink-0 text-green-500" />
                                        <span className="min-w-0 text-sm font-medium text-card-foreground">{t('requestContent')}</span>
                                        {requestTruncated && <Badge variant="outline" className="shrink-0 border-amber-500/40 text-xs text-amber-600 dark:text-amber-400">{t('truncated')}</Badge>}
                                        <Badge variant="secondary" className="ml-auto shrink-0 text-xs">{log.input_tokens.toLocaleString()} {t('tokens')}</Badge>
                                        <ChevronDown className={cn('size-4 shrink-0 text-muted-foreground transition-transform motion-reduce:transition-none', requestExpanded && 'rotate-180')} />
                                    </button>
                                    {!hasDebugAttempts && <LogReplayDryRunButton log={log} />}
                                </div>
                                <AnimatePresence initial={false}>
                                    {requestExpanded && (
                                        <motion.div
                                            key="desktop-request-body"
                                            initial={panelSwapInitial}
                                            animate={panelSwapAnimate}
                                            exit={panelSwapExit}
                                            transition={panelSwapTransition}
                                            className="scrollbar min-h-0 flex-1 overflow-auto border-t border-border bg-background/20"
                                        >
                                            {requestPanelBody}
                                        </motion.div>
                                    )}
                                </AnimatePresence>
                            </section>
                        </div>

                        <section className="flex h-full min-h-0 flex-1 flex-col overflow-hidden rounded-2xl border border-border bg-muted/30">
                            <div className="flex shrink-0 flex-wrap items-center gap-2 border-b border-border bg-muted/50 px-4 py-3">
                                <MessageSquare className="size-4 shrink-0 text-purple-500" />
                                <span className="min-w-0 text-sm font-medium text-card-foreground">{t('selectedAttempt')}</span>
                                {selectedAttempt && <Badge className={cn('shrink-0 border-0 px-1.5 text-[10px] font-bold uppercase', getAttemptStatusClass(selectedAttempt.status))}>{statusT(getAttemptStatusLabelKey(selectedAttempt.status))}</Badge>}
                                {(selectedAttempt?.status === 'failed' || selectedAttempt?.status === 'canceled') && <UpstreamStatusBadge code={selectedAttempt.upstream_status_code} />}
                            </div>
                            <div id={`response-panel-${log.id}`} className="scrollbar min-h-0 flex-1 overflow-auto">
                                {responsePanelBody}
                            </div>
                        </section>
                    </motion.div>
                )}
            </AnimatePresence>
            <LogMetrics log={log} brandColor={brandColor} totalTime={liveDuration} collapsibleMobile />
        </div>
    );
}

/**
 * 旧布局的响应正文：按需通过鉴权正文 API 取得正文与生成图片，
 * 失败时沿用日志快照正文，正文与快照都缺失时复用既有的不可用占位。
 */
function LegacyResponseBody({ log }: { log: RelayLog }) {
    const t = useTranslations('log.card');
    const { isOpen } = useMorphingDialog();
    const isActive = log.state === 'running' || log.state === 'committed';
    const responseBody = useLogResponseBody(log.id, log.started_at, isOpen && !isActive);
    const content = responseBody.data?.content ?? log.response_content;
    const preview = responseBody.data?.preview ?? log.response_content_preview;
    const truncated = responseBody.data?.truncated ?? log.response_content_truncated;
    const storedLabel = isActive ? undefined : `octopus-log-${log.id}-response`;

    if (responseBody.error && !content) {
        return <div className="flex h-full items-center justify-center px-4 text-xs text-destructive">{t('detailUnavailable')}</div>;
    }

    return (
        <LogBodyContent
            content={content}
            preview={preview}
            truncated={truncated}
            fallbackText={t('noResponseContent')}
            storedLabel={storedLabel}
            images={responseBody.data?.images}
        />
    );
}

function LogModel({ log, kind, state }: { log: RelayLog; kind: 'request' | 'upstream'; state: string }) {
    const model = kind === 'request' ? log.request_model_name : log.upstream_model_name || log.actual_model_name;
    const context = { logId: log.id, kind, model, channelId: log.channel, state };
    return (
        <>
            <ExtensionSlot id="log.model.before" className="contents" context={context} />
            <ExtensionRegion id="core.log.model" instanceId={`${log.id}:${kind}`} context={context}>
                <span className={cn('min-w-0 break-words', kind === 'request' ? 'font-semibold text-card-foreground' : 'text-muted-foreground')} title={model}>
                    {model}
                </span>
            </ExtensionRegion>
            <ExtensionSlot id="log.model.after" className="contents" context={context} />
        </>
    );
}

export function BuiltinLogCard({ log }: { log: RelayLog }) {
    const t = useTranslations('log.card');
    const locale = useLocale();
    const { resolvedTheme } = useTheme();
    const liveDuration = useLiveLogDuration(log);
    const { Icon: ModelIcon, className: iconClassName, color: rawBrandColor } = useMemo(
        () => getModelIcon(log.actual_model_name),
        [log.actual_model_name]
    );
    const brandColor = getSafeBrandColor(rawBrandColor, resolvedTheme);

    const requestAPIKeyName = useMemo(() => log.request_api_key_name?.trim() ?? '', [log.request_api_key_name]);
    const statusT = useTranslations('log.status');
    const reasoningEffort = log.reasoning_effort?.trim() ?? '';

    const hasError = !!log.error;
    const isActive = log.state === 'running' || log.state === 'committed';
    const requestState = log.state ?? (hasError ? 'failed' : 'success');
    const showRequestUpstreamStatus = requestState === 'failed' || requestState === 'canceled';
    const firstTokenDuration = isActive && log.ftut <= 0 ? '—' : formatDuration(log.ftut);
    const hasMultipleAttempts = log.attempts && log.attempts.length > 1;
    const orderedAttempts = useMemo(() => sortAttempts(log.attempts ?? []), [log.attempts]);
    const lastUsedKeyAttempt = useMemo(() => {
        for (let index = orderedAttempts.length - 1; index >= 0; index--) {
            const attempt = orderedAttempts[index];
            if (attempt.status !== 'skipped' && attempt.status !== 'circuit_break' && (attempt.channel_key_id ?? 0) > 0) {
                return attempt;
            }
        }
        return undefined;
    }, [orderedAttempts]);
    return (
        <MorphingDialog>
                <MorphingDialogTrigger
                    className={cn(
                        "rounded-3xl border bg-card transition-colors motion-reduce:transition-none active:bg-primary/10 w-full text-left",
                        hasError ? "border-destructive/40 hover:border-destructive/65" : "border-border hover:border-primary/50",
                    )}
                >
                    <div data-octopus-id="core.log.item" data-octopus-instance={String(log.id)} className={cn("p-4 grid grid-cols-[auto_1fr] gap-4", hasError ? "items-start" : "items-center")}>
                        <ModelIcon aria-hidden="true" className={iconClassName} width={40} height={40} />
                        <div className="min-w-0 flex flex-col gap-3">
                            <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-sm">
                                <LogModel log={log} kind="request" state={requestState} />
                                {reasoningEffort && <span className="min-w-0 max-w-full break-words text-xs font-normal text-muted-foreground">{reasoningEffort}</span>}
                                <ArrowRight className="size-3.5 shrink-0 text-muted-foreground/50" />
                                {hasMultipleAttempts ? (
                                    <RetryBadgeWithTooltip
                                        channelName={log.channel_name}
                                        brandColor={brandColor}
                                        rateMultiplier={log.rate_multiplier}
                                        attempts={orderedAttempts}
                                    />
                                ) : (
                                    <Badge
                                        variant="secondary"
                                        className="min-w-0 max-w-full shrink-0 whitespace-normal px-1.5 py-0 text-xs"
                                        style={{ backgroundColor: `${brandColor}15`, color: brandColor }}
                                    >
                                        <span className="min-w-0 break-words">{log.channel_name}</span>
                                        {log.channel > 0 && formatRateMultiplier(log.rate_multiplier, locale) && (
                                            <span className="ml-1 shrink-0 opacity-80">x{formatRateMultiplier(log.rate_multiplier, locale)}</span>
                                        )}
                                    </Badge>
                                )}
                                <ChannelKeyLabel attempt={lastUsedKeyAttempt} nameOnly />
                                <LogModel log={log} kind="upstream" state={requestState} />
                                <ModelMismatchBadge log={log} />
                                {log.is_overview && log.state && (
                                    <Badge variant="outline" className="shrink-0 text-[10px] uppercase">
                                        {statusT(log.state)}
                                    </Badge>
                                )}
                                {showRequestUpstreamStatus && <UpstreamStatusBadge code={log.upstream_status_code} />}
                                {log.attempts?.some(a => a.sticky) && (
                                    <Pin className="size-3.5 shrink-0 text-amber-600 dark:text-amber-400" />
                                )}
                            </div>
                            <ExtensionRegion id="core.log.metrics" instanceId={String(log.id)} context={{
                                logId: log.id, inputTokens: log.input_tokens, outputTokens: log.output_tokens, cost: log.cost, durationMs: liveDuration,
                            }}>
                                <div className="grid grid-cols-2 gap-x-3 gap-y-2 text-xs leading-5 tabular-nums text-muted-foreground sm:grid-cols-3 lg:grid-cols-5 [&_svg]:translate-y-px">
                                    <div className="flex min-w-0 items-center gap-1.5">
                                        <Clock className="size-3.5 shrink-0" style={{ color: brandColor }} />
                                        <span className="min-w-0 truncate" title={formatTime(log.time, locale)}>{formatTime(log.time, locale)}</span>
                                    </div>
                                    {requestAPIKeyName && (
                                        <div className="flex min-w-0 items-center gap-1.5">
                                            <KeyRound className="size-3.5 shrink-0 text-amber-600 dark:text-amber-400" />
                                            <span className="min-w-0 truncate" title={requestAPIKeyName}>{requestAPIKeyName}</span>
                                        </div>
                                    )}
                                    <div className="flex min-w-0 items-center gap-1.5">
                                        <Zap className="size-3.5 shrink-0 text-amber-600 dark:text-amber-400" />
                                        <span className="min-w-0 truncate" title={`${t('firstToken')} ${firstTokenDuration}`}>{t('firstToken')} {firstTokenDuration}</span>
                                    </div>
                                    <div className="flex min-w-0 items-center gap-1.5">
                                        <Cpu className="size-3.5 shrink-0 text-sky-600 dark:text-sky-400" />
                                        <span className="min-w-0 truncate" title={`${t('totalTime')} ${formatDuration(liveDuration)}`}>{t('totalTime')} {formatDuration(liveDuration)}</span>
                                    </div>
                                    <div className="flex min-w-0 items-center gap-1.5">
                                        <ArrowDownToLine className="size-3.5 shrink-0 text-emerald-600 dark:text-emerald-400" />
                                        <span className="min-w-0 truncate" title={`${t('input')} ${log.input_tokens.toLocaleString()}`}>{t('input')} {log.input_tokens.toLocaleString()}</span>
                                    </div>
                                    <div className="flex min-w-0 items-center gap-1.5">
                                        <ArrowUpFromLine className="size-3.5 shrink-0 text-purple-600 dark:text-purple-400" />
                                        <span className="min-w-0 truncate" title={`${t('output')} ${log.output_tokens.toLocaleString()}`}>{t('output')} {log.output_tokens.toLocaleString()}</span>
                                    </div>
                                    <div className="flex min-w-0 items-center gap-1.5">
                                        <ArrowDownToLine className="size-3.5 shrink-0 text-cyan-600 dark:text-cyan-400" />
                                        <span className="min-w-0 truncate" title={`${t('cacheTokens')} ${log.cached_tokens?.toLocaleString() ?? '—'}`}>{t('cacheTokens')} {log.cached_tokens?.toLocaleString() ?? '—'}</span>
                                    </div>
                                    <div className="flex min-w-0 items-center gap-1.5">
                                        <ArrowDownToLine className="size-3.5 shrink-0 text-cyan-600 dark:text-cyan-400" />
                                        <span className="min-w-0 truncate" title={`${t('cacheRate')} ${formatCacheRate(log.cached_tokens, log.input_tokens, locale)}`}>{t('cacheRate')} {formatCacheRate(log.cached_tokens, log.input_tokens, locale)}</span>
                                    </div>
                                    <div className="flex min-w-0 items-center gap-1.5">
                                        <Gauge className="size-3.5 shrink-0 text-rose-600 dark:text-rose-400" />
                                        <span className="min-w-0 truncate" title={`${t('outputSpeed')} ${formatOutputSpeed(log.output_tokens, liveDuration, log.ftut, locale, t('tokensPerSecondUnit'))}`}>{t('outputSpeed')} {formatOutputSpeed(log.output_tokens, liveDuration, log.ftut, locale, t('tokensPerSecondUnit'))}</span>
                                    </div>
                                    <div className="flex min-w-0 items-center gap-1.5">
                                        <DollarSign className="size-3.5 shrink-0 text-emerald-600 dark:text-emerald-400" />
                                        <span className="min-w-0 truncate font-medium text-emerald-600 dark:text-emerald-400" title={`${t('cost')} ${Number(log.cost).toFixed(6)}`}>{t('cost')} {Number(log.cost).toFixed(6)}</span>
                                    </div>
                                </div>
                            </ExtensionRegion>
                            {hasError && (
                                <div className="p-2.5 rounded-xl bg-destructive/10 border border-destructive/20 overflow-hidden">
                                    <p className="text-xs text-destructive line-clamp-2">{log.error}</p>
                                </div>
                            )}
                        </div>
                    </div>
                </MorphingDialogTrigger>
                <MorphingDialogContainer>
                    <MorphingDialogContent className="relative flex h-full max-h-full w-full max-w-full flex-col overflow-hidden rounded-3xl bg-card px-4 py-5 text-card-foreground sm:px-6 md:w-[80vw]">
                        <MorphingDialogClose className="top-4 right-5 text-muted-foreground hover:text-foreground " />
                        <MorphingDialogTitle className="scrollbar mb-3 flex max-h-[40%] min-w-0 shrink-0 flex-wrap items-center gap-2 overflow-y-auto pl-2 pr-12 text-sm md:mb-4">
                            <ModelIcon aria-hidden="true" className={cn(iconClassName, "shrink-0")} width={28} height={28} />
                            <span className="min-w-0 max-w-full break-words font-semibold text-card-foreground">{log.request_model_name}</span>
                            {reasoningEffort && <span className="min-w-0 max-w-full break-words text-xs font-normal text-muted-foreground">{reasoningEffort}</span>}
                            <ArrowRight className="size-3.5 shrink-0 text-muted-foreground/50" />
                            {hasMultipleAttempts ? (
                                <RetryBadgeWithTooltip
                                    channelName={log.channel_name}
                                    brandColor={brandColor}
                                    rateMultiplier={log.rate_multiplier}
                                    attempts={orderedAttempts}
                                />
                            ) : (
                                <Badge
                                    variant="secondary"
                                    className="min-w-0 max-w-full shrink-0 whitespace-normal px-1.5 py-0 text-xs"
                                    style={{ backgroundColor: `${brandColor}15`, color: brandColor }}
                                >
                                    <span className="min-w-0 break-words">{log.channel_name}</span>
                                    {log.channel > 0 && formatRateMultiplier(log.rate_multiplier, locale) && (
                                        <span className="ml-1 shrink-0 opacity-80">({t('rateMultiplier')} {formatRateMultiplier(log.rate_multiplier, locale)})</span>
                                    )}
                                </Badge>
                            )}
                            <span className="min-w-0 max-w-full break-words text-muted-foreground">{log.upstream_model_name || log.actual_model_name}</span>
                            <ModelMismatchBadge log={log} />
                            {log.is_overview && log.state && (
                                <Badge variant="outline" className="shrink-0 text-[10px] uppercase">
                                    {statusT(log.state)}
                                </Badge>
                            )}
                            {showRequestUpstreamStatus && <UpstreamStatusBadge code={log.upstream_status_code} />}
                            {log.attempts?.some(a => a.sticky) && (
                                <Pin className="size-3.5 shrink-0 text-amber-500" />
                            )}
                        </MorphingDialogTitle>

                        <MorphingDialogDescription className="flex-1 min-h-0">
                            <ExtensionBoundary
                                id="core.log.detail"
                                instanceId={String(log.id)}
                                defaultComponent={BuiltinLogDetail}
                                componentProps={{
                                    instanceId: String(log.id),
                                    children: (
                                        <>
                                {log.is_overview ? (
                                    <LiveOverviewDetails log={log} brandColor={brandColor} />
                                ) : (
                                    <div className="max-md:scrollbar flex h-full min-h-0 min-w-0 flex-1 flex-col gap-4 overflow-auto md:grid md:grid-cols-2 md:overflow-hidden">
                                    <div className="order-2 flex min-h-0 shrink-0 min-w-0 flex-col overflow-hidden rounded-2xl border border-border bg-muted/30 md:order-none md:flex-1">
                                        <div className="@container/replay flex shrink-0 flex-wrap items-center gap-2 border-b border-border bg-muted/50 px-3 py-2.5 md:px-4 md:py-3">
                                            <Send className="size-4 shrink-0 text-green-500" />
                                            <span className="min-w-0 text-sm font-medium text-card-foreground">{t('requestContent')}</span>
                                            {log.request_content_truncated && (
                                                <Badge variant="outline" className="shrink-0 border-amber-500/40 text-xs text-amber-600 dark:text-amber-400">
                                                    {t('truncated')}
                                                </Badge>
                                            )}
                                            <Badge variant="secondary" className="ml-auto shrink-0 text-xs">
                                                {log.input_tokens.toLocaleString()} {t('tokens')}
                                            </Badge>
                                            <LogReplayDryRunButton log={log} />
                                        </div>
                                        <div className="scrollbar max-h-[30dvh] overflow-auto md:min-h-0 md:flex-1 md:max-h-none">
                                            <LogBodyBoundary kind="request" log={log} mode="regular"><LogBodyContent content={log.request_content} fallbackText={t('noRequestContent')} storedLabel={isActive ? undefined : `octopus-log-${log.id}-request`} /></LogBodyBoundary>
                                        </div>
                                    </div>

                                    <div className="contents md:flex md:min-h-0 md:flex-1 md:flex-col md:gap-4 md:overflow-hidden">
                                        <section className="order-1 flex min-h-0 shrink-0 min-w-0 flex-col overflow-hidden rounded-2xl border border-border bg-muted/30 md:order-none md:flex-[1.1]">
                                            <div className="flex shrink-0 flex-wrap items-center gap-2 border-b border-border bg-muted/50 px-3 py-2.5 md:px-4 md:py-3">
                                                <RotateCw className="size-4 shrink-0 text-muted-foreground" />
                                                <span className="min-w-0 text-sm font-medium text-card-foreground">{t('attemptHistory')}</span>
                                                <Badge variant="secondary" className="shrink-0 text-xs">{orderedAttempts.length} {t('attempts')}</Badge>
                                            </div>
                                            <div className="scrollbar max-h-[30dvh] overflow-auto p-2.5 md:min-h-0 md:flex-1 md:max-h-none">
                                                {orderedAttempts.length > 0 ? (
                                                    <div className="flex flex-col gap-2">
                                                        {orderedAttempts.map((attempt, index) => (
                                                            <div
                                                                key={`${getAttemptOrder(attempt)}-${index}`}
                                                                className={cn(
                                                                    "flex min-w-0 flex-col gap-1.5 rounded-xl border p-2.5 text-xs",
                                                                    attempt.status === 'success'
                                                                        ? "border-primary/20 bg-primary/5"
                                                                        : "border-destructive/20 bg-destructive/5",
                                                                )}
                                                            >
                                                                <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
                                                                    <span className="shrink-0 font-mono text-[10px] text-muted-foreground">
                                                                        {t('attemptNumber', { number: index + 1 })}
                                                                    </span>
                                                                    <Badge
                                                                        variant="outline"
                                                                        className={cn(
                                                                            "shrink-0 border-0 px-1.5 text-[10px] font-bold uppercase",
                                                                            getAttemptStatusClass(attempt.status),
                                                                        )}
                                                                    >
                                                                        {statusT(getAttemptStatusLabelKey(attempt.status))}
                                                                    </Badge>
                                                                    {(attempt.status === 'failed' || attempt.status === 'canceled') && <UpstreamStatusBadge code={attempt.upstream_status_code} />}
                                                                    <span className="min-w-0 break-words font-semibold text-foreground">{attempt.channel_name}</span>
                                                                    <ChannelKeyLabel attempt={attempt} />
                                                                    {attempt.model_name && <span className="min-w-0 max-w-full break-words text-muted-foreground">({attempt.model_name})</span>}
                                                                    {attempt.sticky && <Pin className="size-3.5 shrink-0 text-amber-500" />}
                                                                    {attempt.rate_multiplier >= 0 && <span className="shrink-0 text-muted-foreground">x{formatRateMultiplier(attempt.rate_multiplier, locale)}</span>}
                                                                    {attempt.duration > 0 && <span className="shrink-0 tabular-nums text-muted-foreground">{formatDuration(attempt.duration)}</span>}
                                                                    <span className="shrink-0 tabular-nums text-muted-foreground">{formatAttemptStartedAt(attempt.started_at_ms, locale)}</span>
                                                                </div>
                                                                {attempt.msg && (
                                                                    <div className="whitespace-pre-wrap wrap-break-word border-l-2 border-destructive/30 pl-2 text-[11px] leading-relaxed text-destructive/90">
                                                                        {attempt.msg}
                                                                    </div>
                                                                )}
                                                                {attempt.extension_decision && (
                                                                    <LogAttemptExtensionDecisionView decision={attempt.extension_decision} />
                                                                )}
                                                                <ExtensionSlot id="log.attempt.detail" context={{ attempt, log }} />
                                                            </div>
                                                        ))}
                                                    </div>
                                                ) : (
                                                    <div className="flex h-full items-center justify-center text-xs text-muted-foreground">
                                                        {t('noAttempts')}
                                                    </div>
                                                )}
                                            </div>
                                        </section>

                                        <section className="order-3 flex min-h-0 shrink-0 min-w-0 flex-col overflow-hidden rounded-2xl border border-border bg-muted/30 md:order-none md:flex-1">
                                            <div className="flex shrink-0 flex-wrap items-center gap-2 border-b border-border bg-muted/50 px-3 py-2.5 md:px-4 md:py-3">
                                                <MessageSquare className="size-4 shrink-0 text-purple-500" />
                                                <span className="min-w-0 text-sm font-medium text-card-foreground">{t('finalResponse')}</span>
                                                {log.response_content_truncated && !log.response_content_preview && (
                                                    <Badge variant="outline" className="shrink-0 border-amber-500/40 text-xs text-amber-600 dark:text-amber-400">
                                                        {t('truncated')}
                                                    </Badge>
                                                )}
                                                <Badge variant="secondary" className="ml-auto shrink-0 text-xs">
                                                    {log.output_tokens.toLocaleString()} {t('tokens')}
                                                </Badge>
                                            </div>
                                            <div className={cn("scrollbar overflow-auto md:min-h-0 md:flex-1 md:max-h-none", log.response_content_truncated && log.response_content_preview ? "max-h-[50dvh]" : "max-h-[30dvh]")}>
                                                {log.error && (
                                                    <div className="relative border-b border-destructive/20 bg-destructive/5 p-3">
                                                        <CopyIconButton
                                                            text={log.error}
                                                            className="absolute right-2 top-2 rounded-md p-1 text-destructive/60 hover:bg-destructive/10 hover:text-destructive"
                                                            copyIconClassName="size-4"
                                                            checkIconClassName="size-4"
                                                        />
                                                        <p className="whitespace-pre-wrap wrap-break-word pr-8 text-sm leading-relaxed text-destructive">
                                                            {log.error}
                                                        </p>
                                                    </div>
                                                )}
                                                <LogBodyBoundary kind="response" log={log} mode="regular"><LegacyResponseBody log={log} /></LogBodyBoundary>
                                            </div>
                                        </section>
                                    </div>
                                </div>
                                )}
                                <div className="flex shrink-0 flex-col gap-2 empty:hidden">
                                    <LogRequestExtensionDecisionView log={log} />
                                    <ExtensionSlot id="log.request.detail" context={{ log }} />
                                </div>
                                        </>
                                    ),
                                }}
                            />
                        </MorphingDialogDescription>

                        {!log.is_overview && <LogMetrics log={log} brandColor={brandColor} />}
                    </MorphingDialogContent>
                </MorphingDialogContainer>
            </MorphingDialog>
    );
}

export function LogCard({ log }: { log: RelayLog }) {
    return (
        <ExtensionBoundary
            id="core.log.item"
            instanceId={String(log.id)}
            defaultComponent={BuiltinLogCard}
            componentProps={{ log }}
        />
    );
}
