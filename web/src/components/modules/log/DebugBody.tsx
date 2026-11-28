import { useState } from 'react';
import { AlertTriangle, ArrowDownToLine, ArrowUpFromLine, Loader2 } from 'lucide-react';
import { useLocale, useTranslations } from 'use-intl';
import { ApiError } from '@/api/client';
import { type RelayLog, type ChannelAttempt, useLogDebugBody } from '@/api/endpoints/log';
import { useMorphingDialog } from '@/components/ui/morphing-dialog';
import { cn } from '@/lib/utils';
import { LogBodyContent } from './Body';
import { formatBytes } from './format';

export function LogDebugBody({ log, attempt }: { log: RelayLog; attempt: ChannelAttempt }) {
    const t = useTranslations('log.card');
    const locale = useLocale();
    const { isOpen } = useMorphingDialog();
    const [kind, setKind] = useState<'request' | 'response'>('response');
    const index = attempt.attempt_index ?? attempt.attempt_num;
    const running = attempt.status === 'running';
    const body = useLogDebugBody(log.id, log.started_at, index, kind, running, isOpen);
    const data = body.data;
    const isNotFound = body.error instanceof ApiError && body.error.status === 404;
    const storedLabel = running
        ? undefined
        : `octopus-log-${log.id}-attempt-${index}-raw-${kind}${data?.encoding === 'base64' ? '-base64' : ''}`;
    const hasNotice = Boolean(data && (data.truncated || !data.complete || data.encoding === 'base64'));
    const showSizeSummary = Boolean(data && (data.truncated || !data.complete || data.captured_bytes !== data.stored_bytes));

    return (
        <div className="flex min-h-0 flex-col">
            <div className="flex min-w-0 flex-wrap items-center gap-1.5 border-b border-border/70 px-3 py-1.5 md:px-4">
                <div role="group" aria-label={t('debug.kindGroup')} className="flex shrink-0 items-center gap-1">
                    <button
                        type="button"
                        aria-pressed={kind === 'request'}
                        onClick={() => setKind('request')}
                        className={cn(
                            'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring flex items-center gap-1 rounded-md px-1.5 py-1 text-[11px] transition-colors motion-reduce:transition-none',
                            kind === 'request'
                                ? 'bg-primary/10 text-foreground'
                                : 'text-muted-foreground hover:bg-muted hover:text-foreground',
                        )}
                    >
                        <ArrowUpFromLine className="size-3.5 shrink-0" aria-hidden="true" />
                        {t('debug.request')}
                    </button>
                    <button
                        type="button"
                        aria-pressed={kind === 'response'}
                        onClick={() => setKind('response')}
                        className={cn(
                            'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring flex items-center gap-1 rounded-md px-1.5 py-1 text-[11px] transition-colors motion-reduce:transition-none',
                            kind === 'response'
                                ? 'bg-primary/10 text-foreground'
                                : 'text-muted-foreground hover:bg-muted hover:text-foreground',
                        )}
                    >
                        <ArrowDownToLine className="size-3.5 shrink-0" aria-hidden="true" />
                        {t('debug.response')}
                    </button>
                </div>
                {running && kind === 'response' && (
                    <span className="ml-auto inline-flex items-center gap-1 text-[11px] text-muted-foreground">
                        <Loader2 className="size-3 shrink-0 animate-spin motion-reduce:animate-none" aria-hidden="true" />
                        {t('debug.liveRefreshing')}
                    </span>
                )}
            </div>
            {hasNotice && data && (
                <div className="flex flex-col gap-1 border-b border-border/70 bg-amber-500/5 px-3 py-2.5 text-xs leading-relaxed md:px-4">
                    <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5">
                        <AlertTriangle className="size-3.5 shrink-0 text-amber-600 dark:text-amber-400" aria-hidden="true" />
                        <span className="font-medium text-amber-700 dark:text-amber-300">{t('debug.noticeTitle')}</span>
                        {showSizeSummary && (
                            <span className="min-w-0 break-words tabular-nums text-muted-foreground">
                                {t('debug.capturedSize')} {formatBytes(data.captured_bytes, locale)}
                                {' · '}
                                {t('storedSize')} {formatBytes(data.stored_bytes, locale)}
                            </span>
                        )}
                    </div>
                    <div className="space-y-0.5 text-muted-foreground">
                        {data.truncated && <p>{t('debug.truncated')}</p>}
                        {!data.complete && <p>{t(running ? 'responseStreaming' : 'debug.incomplete')}</p>}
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
    );
}
