import { useCallback, useEffect, useRef, useState } from 'react';
import { AnimatePresence, motion, useReducedMotion } from 'motion/react';
import { AlertTriangle, ArrowDownToLine, ArrowUpFromLine, Check, ChevronDown, Copy, Info, Loader2 } from 'lucide-react';
import { useLocale, useTranslations } from 'use-intl';
import { ApiError } from '@/api/client';
import { type RelayLog, type ChannelAttempt, type RelayLogDebugHeader, useLogDebugBody } from '@/api/endpoints/log';
import { useMorphingDialog } from '@/components/ui/morphing-dialog-context';
import { toast } from '@/components/common/Toast';
import { copyText } from '@/lib/clipboard';
import { cn } from '@/lib/utils';
import { EASING, REDUCED_MOTION_TRANSITION } from '@/lib/animations/fluid-transitions';
import { LogBodyContent } from './Body';
import { formatBytes } from './format';

export interface LogDebugBodyPanelProps {
    log: RelayLog;
    attempt: ChannelAttempt;
    kind: 'request' | 'response';
    /** 弹窗内作为独立卡片呈现时开启，避免被父容器隐藏时重复发起请求。 */
    enabled?: boolean;
    /** 面板顶部额外状态徽标，用于区分原始请求与原始响应卡片。 */
    headerExtra?: React.ReactNode;
    /** 手机端已有顶部分段 Tab 时隐藏重复标题栏。 */
    hideHeader?: boolean;
}

function DebugHeadersSection({
    kind,
    headers,
    truncated,
}: {
    kind: 'request' | 'response';
    headers: readonly RelayLogDebugHeader[];
    truncated: boolean;
}) {
    const t = useTranslations('log.card');
    const copyT = useTranslations('common.copy');
    const shouldReduceMotion = useReducedMotion() ?? false;
    const [open, setOpen] = useState(false);
    const [copied, setCopied] = useState(false);
    const copyButtonRef = useRef<HTMLButtonElement | null>(null);
    const copiedTimerRef = useRef<number | null>(null);

    useEffect(() => () => {
        if (copiedTimerRef.current !== null) {
            window.clearTimeout(copiedTimerRef.current);
        }
    }, []);

    const handleCopy = useCallback(async () => {
        const text = headers.map((header) => `${header.name}: ${header.value}`).join('\n');
        try {
            await copyText(text);
        } catch (cause) {
            if (copiedTimerRef.current !== null) {
                window.clearTimeout(copiedTimerRef.current);
                copiedTimerRef.current = null;
            }
            setCopied(false);
            toast.error(copyT('failed'), {
                description: cause instanceof Error ? cause.message : String(cause),
            });
            return;
        } finally {
            copyButtonRef.current?.focus();
        }
        setCopied(true);
        toast.success(copyT('success'));
        if (copiedTimerRef.current !== null) {
            window.clearTimeout(copiedTimerRef.current);
        }
        copiedTimerRef.current = window.setTimeout(() => setCopied(false), 2000);
    }, [copyT, headers]);

    return (
        <div className="border-b border-border/70 bg-muted/20">
            <div className="flex items-center justify-between gap-2 px-3 py-2 md:px-4">
                <button
                    type="button"
                    aria-expanded={open}
                    onClick={() => setOpen((value) => !value)}
                    className="flex min-w-0 items-center gap-1.5 rounded-md text-xs font-medium text-foreground transition-colors hover:text-foreground/80 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
                >
                    <ChevronDown
                        className={cn(
                            'size-3.5 shrink-0 text-muted-foreground transition-transform duration-150 motion-reduce:transition-none',
                            open && 'rotate-180',
                        )}
                        aria-hidden="true"
                    />
                    <span className="truncate">{t(kind === 'request' ? 'debug.requestHeaders' : 'debug.responseHeaders')}</span>
                    <span className="rounded-full border border-border/70 bg-muted/60 px-1.5 py-0.5 text-[10px] font-normal tabular-nums text-muted-foreground">
                        {headers.length}
                    </span>
                </button>
                <button
                    type="button"
                    ref={copyButtonRef}
                    onClick={() => void handleCopy()}
                    disabled={headers.length === 0}
                    aria-label={t('debug.copyHeaders')}
                    title={t('debug.copyHeaders')}
                    className="flex shrink-0 items-center gap-1 rounded-md px-1.5 py-1 text-[11px] text-muted-foreground transition-colors motion-reduce:transition-none hover:bg-muted hover:text-foreground focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring disabled:opacity-50"
                >
                    {copied ? <Check className="size-3.5 shrink-0" aria-hidden="true" /> : <Copy className="size-3.5 shrink-0" aria-hidden="true" />}
                    <span>{t('debug.copyHeaders')}</span>
                </button>
            </div>
            <AnimatePresence initial={false}>
                {open && (
                    <motion.div
                        key="headers-panel"
                        initial={shouldReduceMotion ? { opacity: 0 } : { opacity: 0, height: 0 }}
                        animate={shouldReduceMotion ? { opacity: 1 } : { opacity: 1, height: 'auto' }}
                        exit={shouldReduceMotion ? { opacity: 0 } : { opacity: 0, height: 0 }}
                        transition={shouldReduceMotion ? REDUCED_MOTION_TRANSITION : { duration: 0.18, ease: EASING.easeOutCubic }}
                        className="overflow-hidden border-t border-border/50 bg-background/40"
                    >
                        {truncated && (
                            <p className="border-b border-border/50 bg-amber-500/5 px-3 py-1.5 text-[11px] text-amber-700 dark:text-amber-300 md:px-4">
                                {t('debug.headersTruncated')}
                            </p>
                        )}
                        <dl className="scrollbar max-h-56 overflow-y-auto overscroll-contain px-3 py-2 font-mono text-[11px] leading-relaxed md:px-4">
                            {headers.map((header, idx) => {
                                const isRedacted = header.value.endsWith('[REDACTED]');
                                return (
                                    <div
                                        key={`${header.name}-${idx}`}
                                        className="grid grid-cols-1 gap-x-3 gap-y-0.5 border-b border-border/30 py-1 last:border-b-0 sm:grid-cols-[minmax(8rem,auto)_minmax(0,1fr)]"
                                    >
                                        <dt className="break-all font-medium text-muted-foreground">{header.name}</dt>
                                        <dd
                                            className={cn(
                                                'min-w-0 break-all',
                                                isRedacted ? 'italic text-muted-foreground/75' : 'text-foreground',
                                            )}
                                        >
                                            {header.value}
                                        </dd>
                                    </div>
                                );
                            })}
                        </dl>
                    </motion.div>
                )}
            </AnimatePresence>
        </div>
    );
}

/**
 * 某次渠道尝试的单个原始报文面板（原始请求或原始响应）。
 * 在桌面端可左右并排各放一个，在手机端按 Tab 切换呈现。
 */
export function LogDebugBodyPanel({
    log,
    attempt,
    kind,
    enabled = true,
    headerExtra,
    hideHeader = false,
}: LogDebugBodyPanelProps) {
    const t = useTranslations('log.card');
    const locale = useLocale();
    const { isOpen } = useMorphingDialog();
    const index = attempt.attempt_index ?? attempt.attempt_num;
    const running = attempt.status === 'running';
    const body = useLogDebugBody(log.id, log.started_at, index, kind, running, isOpen && enabled);
    const data = body.data;
    const isNotFound = body.error instanceof ApiError && body.error.status === 404;
    const storedLabel = running
        ? undefined
        : `octopus-log-${log.id}-attempt-${index}-raw-${kind}${data?.encoding === 'base64' ? '-base64' : ''}`;
    const unconfirmedEnd = Boolean(data && !data.complete && !running);
    const hasNotice = Boolean(data && (data.truncated || unconfirmedEnd || data.encoding === 'base64'));
    const noticeWarning = Boolean(data?.truncated || (unconfirmedEnd && attempt.status !== 'success'));
    const NoticeIcon = noticeWarning ? AlertTriangle : Info;
    const showSizeSummary = Boolean(data && (data.truncated || !data.complete || data.captured_bytes !== data.stored_bytes));

    const Icon = kind === 'request' ? ArrowUpFromLine : ArrowDownToLine;
    const iconColor = kind === 'request' ? 'text-emerald-600 dark:text-emerald-400' : 'text-purple-600 dark:text-purple-400';
    const title = t(kind === 'request' ? 'debug.upstreamRequest' : 'debug.upstreamResponse');

    return (
        <section className="flex min-h-0 flex-1 flex-col overflow-hidden rounded-2xl border border-border bg-muted/30">
            {!hideHeader && (
                <div className="flex shrink-0 flex-wrap items-center gap-2 border-b border-border bg-muted/50 px-3 py-2.5 md:px-4 md:py-3">
                    <Icon className={cn('size-4 shrink-0', iconColor)} aria-hidden="true" />
                    <span className="min-w-0 text-sm font-medium text-card-foreground">{title}</span>
                    {headerExtra}
                    {running && kind === 'response' && (
                        <span className="ml-auto inline-flex shrink-0 items-center gap-1 text-[11px] text-muted-foreground">
                            <Loader2 className="size-3 shrink-0 animate-spin motion-reduce:animate-none" aria-hidden="true" />
                            {t('debug.liveRefreshing')}
                        </span>
                    )}
                </div>
            )}
            <div className="scrollbar min-h-0 flex-1 overflow-auto overscroll-contain">
                {hideHeader && running && kind === 'response' && (
                    <div className="flex items-center justify-end gap-1 border-b border-border/70 px-3 py-1.5 text-[11px] text-muted-foreground">
                        <Loader2 className="size-3 shrink-0 animate-spin motion-reduce:animate-none" aria-hidden="true" />
                        {t('debug.liveRefreshing')}
                    </div>
                )}
                {hasNotice && data && (
                    <div className={cn('flex flex-col gap-1 border-b border-border/70 px-3 py-2.5 text-xs leading-relaxed md:px-4', noticeWarning ? 'bg-amber-500/5' : 'bg-muted/50')}>
                        <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5">
                            <NoticeIcon className={cn('size-3.5 shrink-0', noticeWarning ? 'text-amber-600 dark:text-amber-400' : 'text-muted-foreground')} aria-hidden="true" />
                            <span className={cn('font-medium', noticeWarning ? 'text-amber-700 dark:text-amber-300' : 'text-foreground')}>{t('debug.noticeTitle')}</span>
                            {showSizeSummary && (
                                <span className="min-w-0 break-words tabular-nums text-muted-foreground">
                                    {t('debug.capturedSize')} {formatBytes(data.captured_bytes, locale)}
                                    {' · '}
                                    {t('storedSize')} {formatBytes(data.stored_bytes, locale)}
                                </span>
                            )}
                        </div>
                        <div className="space-y-0.5 text-muted-foreground">
                            {data.truncated && <p>{t('debug.truncated', { size: formatBytes(data.stored_bytes, locale) })}</p>}
                            {unconfirmedEnd && <p>{t(attempt.status === 'success' ? 'debug.unconfirmedAfterSuccess' : 'debug.incomplete')}</p>}
                            {data.encoding === 'base64' && <p>{t('debug.base64')}</p>}
                        </div>
                    </div>
                )}
                {body.isLoading ? (
                    <div className="flex min-h-32 items-center justify-center">
                        <Loader2 className="size-5 animate-spin motion-reduce:animate-none text-muted-foreground" aria-hidden="true" />
                    </div>
                ) : body.error ? (
                    <div
                        className={cn(
                            'flex min-h-32 items-center justify-center px-3 py-6 text-center text-xs md:px-4',
                            isNotFound ? 'text-muted-foreground' : 'text-destructive',
                        )}
                    >
                        {t(isNotFound ? 'debug.unavailable' : 'detailUnavailable')}
                    </div>
                ) : (
                    <>
                        {data && ((data.headers?.length ?? 0) > 0 || data.headers_truncated) && (
                            <DebugHeadersSection
                                key={`${index}-${kind}-headers`}
                                kind={kind}
                                headers={data.headers ?? []}
                                truncated={data.headers_truncated === true}
                            />
                        )}
                        <LogBodyContent
                            key={`${index}-${kind}`}
                            content={data?.content}
                            truncated={data?.truncated}
                            fallbackText={t(kind === 'request' ? 'noRequestContent' : 'noResponseContent')}
                            storedLabel={storedLabel}
                        />
                    </>
                )}
            </div>
        </section>
    );
}
