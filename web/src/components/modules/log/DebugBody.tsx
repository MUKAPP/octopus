import { AlertTriangle, ArrowDownToLine, ArrowUpFromLine, Info, Loader2 } from 'lucide-react';
import { useLocale, useTranslations } from 'use-intl';
import { ApiError } from '@/api/client';
import { type RelayLog, type ChannelAttempt, useLogDebugBody } from '@/api/endpoints/log';
import { useMorphingDialog } from '@/components/ui/morphing-dialog';
import { cn } from '@/lib/utils';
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
    const iconColor = kind === 'request' ? 'text-green-500' : 'text-purple-500';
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
                    <LogBodyContent
                        key={`${index}-${kind}`}
                        content={data?.content}
                        truncated={data?.truncated}
                        fallbackText={t(kind === 'request' ? 'noRequestContent' : 'noResponseContent')}
                        storedLabel={storedLabel}
                    />
                )}
            </div>
        </section>
    );
}
