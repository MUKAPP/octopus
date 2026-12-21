import { useEffect, useId, useState } from 'react';
import { useTranslations } from 'use-intl';
import { Bug, HelpCircle, ScrollText, Trash2 } from 'lucide-react';
import {
    AlertDialog,
    AlertDialogAction,
    AlertDialogCancel,
    AlertDialogContent,
    AlertDialogDescription,
    AlertDialogFooter,
    AlertDialogHeader,
    AlertDialogTitle,
    AlertDialogTrigger,
} from '@/components/ui/alert-dialog';
import { Button } from '@/components/ui/button';
import { Switch } from '@/components/ui/switch';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/animate-ui/components/animate/tooltip';
import { SettingKey, useSettingList, useSetSetting } from '@/api/setting';
import { useClearLogs } from '@/api/endpoints/log';
import { toast } from '@/components/common/Toast';
import { InlineRetry } from '@/components/common/InlineRetry';

export function SettingLog() {
    const t = useTranslations('setting');
    const tCommon = useTranslations('common');
    const clearLogs = useClearLogs();
    const debugModeId = useId();
    const { data: settings, isError, isFetching, refetch } = useSettingList();
    const setSetting = useSetSetting();
    const [debugEnabled, setDebugEnabled] = useState(false);

    useEffect(() => {
        if (!settings) return;
        const value = settings.find((setting) => setting.key === SettingKey.DebugMode)?.value === 'true';
        queueMicrotask(() => setDebugEnabled(value));
    }, [settings]);

    const handleDebugMode = (enabled: boolean) => {
        const previousValue = debugEnabled;
        setDebugEnabled(enabled);
        setSetting.mutate({ key: SettingKey.DebugMode, value: String(enabled) }, {
            onSuccess: () => toast.success(t('saved')),
            onError: (error) => {
                setDebugEnabled(previousValue);
                toast.error(t('saveFailed'), {
                    description: error instanceof Error ? error.message : String(error),
                });
            },
        });
    };

    const [isClearing, setIsClearing] = useState(false);

    const handleClearLogs = () => {
        setIsClearing(true);
        clearLogs.mutate(undefined, {
            onSuccess: () => {
                toast.success(t('log.clearSuccess'));
                setIsClearing(false);
            },
            onError: (error) => {
                toast.error(t('log.clearFailed'), {
                    description: error instanceof Error ? error.message : String(error),
                });
                setIsClearing(false);
            }
        });
    };

    return (
        <div className="rounded-3xl border border-border bg-card p-6 space-y-5">
            <h2 className="text-lg font-bold text-card-foreground flex items-center gap-2">
                <ScrollText className="h-5 w-5" />
                {t('log.title')}
            </h2>

            {isError && (
                <div role="alert" className="flex items-center justify-between gap-2 rounded-2xl border border-destructive/30 bg-destructive/5 px-3 py-2 text-xs text-muted-foreground">
                    <span>{t('loadFailed')}</span>
                    <InlineRetry label={tCommon('listRetry')} onRetry={() => refetch()} isRetrying={isFetching} className="shrink-0" />
                </div>
            )}

            {/* 调试模式 */}
            <div className="flex items-start justify-between gap-4">
                <div className="min-w-0 flex flex-col gap-1">
                    <div className="flex items-center gap-3">
                        <Bug className="h-5 w-5 shrink-0 text-muted-foreground" />
                        <label htmlFor={debugModeId} className="text-sm font-medium">{t('log.debug.label')}</label>
                        <Tooltip>
                            <TooltipTrigger asChild>
                                <button
                                    type="button"
                                    aria-label={t('log.debug.details')}
                                    className="-m-1 rounded-md p-1 text-muted-foreground outline-hidden transition-colors motion-reduce:transition-none hover:text-foreground focus-visible:ring-[3px] focus-visible:ring-ring/50"
                                >
                                    <HelpCircle className="size-4 cursor-help" />
                                </button>
                            </TooltipTrigger>
                            <TooltipContent className="max-w-[min(22rem,calc(100vw-2rem))]">
                                {t('log.debug.details')}
                            </TooltipContent>
                        </Tooltip>
                    </div>
                    <p id={`${debugModeId}-hint`} className="ml-8 text-xs leading-relaxed text-muted-foreground">
                        {t('log.debug.hint')}
                    </p>
                </div>
                <Switch
                    id={debugModeId}
                    checked={debugEnabled}
                    onCheckedChange={handleDebugMode}
                    disabled={!settings || setSetting.isPending}
                    aria-describedby={`${debugModeId}-hint`}
                    className="mt-0.5 shrink-0"
                />
            </div>

            {/* 清空历史日志 */}
            <div className="flex flex-wrap items-center justify-between gap-3 sm:gap-4">
                <div className="flex items-center gap-3">
                    <Trash2 className="h-5 w-5 shrink-0 text-muted-foreground" />
                    <span className="text-sm font-medium">{t('log.clear.label')}</span>
                </div>
                <AlertDialog>
                    <AlertDialogTrigger asChild>
                        <Button
                            variant="destructive"
                            size="sm"
                            disabled={isClearing}
                            className="rounded-xl"
                        >
                            {isClearing ? t('log.clear.clearing') : t('log.clear.button')}
                        </Button>
                    </AlertDialogTrigger>
                    <AlertDialogContent>
                        <AlertDialogHeader>
                            <AlertDialogTitle>{t('log.clear.confirm.title')}</AlertDialogTitle>
                            <AlertDialogDescription>{t('log.clear.confirm.description')}</AlertDialogDescription>
                        </AlertDialogHeader>
                        <AlertDialogFooter>
                            <AlertDialogCancel>{tCommon('cancel')}</AlertDialogCancel>
                            <AlertDialogAction variant="destructive" onClick={handleClearLogs}>
                                {t('log.clear.confirm.confirm')}
                            </AlertDialogAction>
                        </AlertDialogFooter>
                    </AlertDialogContent>
                </AlertDialog>
            </div>
        </div>
    );
}
