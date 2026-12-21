import { useEffect, useId, useState, useRef } from 'react';
import { useLocale, useTranslations } from 'use-intl';
import { RefreshCw, Clock } from 'lucide-react';
import { Input } from '@/components/ui/input';
import { Button } from '@/components/ui/button';
import { useSettingList, useSetSetting, SettingKey } from '@/api/setting';
import { useLastSyncTime, useSyncChannel } from '@/api/channel';
import { toast } from '@/components/common/Toast';
import { InlineRetry } from '@/components/common/InlineRetry';

export function SettingLLMSync() {
    const t = useTranslations('setting');
    const tCommon = useTranslations('common');
    const locale = useLocale();
    const intervalId = useId();
    const { data: settings, isError, isFetching, refetch } = useSettingList();
    const setSetting = useSetSetting();
    const controlsDisabled = !settings || setSetting.isPending;
    const syncChannel = useSyncChannel();
    const { data: lastSyncTime } = useLastSyncTime();

    const [syncInterval, setSyncInterval] = useState('');
    const initialSyncInterval = useRef('');

    useEffect(() => {
        if (settings) {
            const interval = settings.find(s => s.key === SettingKey.SyncLLMInterval);
            if (interval) {
                queueMicrotask(() => setSyncInterval(interval.value));
                initialSyncInterval.current = interval.value;
            }
        }
    }, [settings]);

    const handleSave = (key: string, value: string, initialValue: string) => {
        if (value === initialValue) return;

        setSetting.mutate({ key, value }, {
            onSuccess: () => {
                toast.success(t('saved'));
                initialSyncInterval.current = value;
            },
            onError: (error) => {
                toast.error(t('saveFailed'), {
                    description: error instanceof Error ? error.message : String(error),
                });
            },
        });
    };

    const handleManualSync = () => {
        syncChannel.mutate(undefined, {
            onSuccess: () => {
                toast.success(t('llmSync.syncSuccess'));
            },
            onError: () => {
                toast.error(t('llmSync.syncFailed'));
            }
        });
    };

    const formatLastSyncTime = (timeStr: string | undefined) => {
        if (!timeStr) return t('llmSync.neverSynced');
        const date = new Date(timeStr);
        if (date.getFullYear() === 1) return t('llmSync.neverSynced');
        return date.toLocaleString(locale);
    };

    return (
        <div className="rounded-3xl border border-border bg-card p-6 space-y-5">
            <h2 className="text-lg font-bold text-card-foreground flex items-center gap-2">
                <RefreshCw className="h-5 w-5" />
                {t('llmSync.title')}
            </h2>

            {isError && (
                <div role="alert" className="flex items-center justify-between gap-2 rounded-2xl border border-destructive/30 bg-destructive/5 px-3 py-2 text-xs text-muted-foreground">
                    <span>{t('loadFailed')}</span>
                    <InlineRetry label={tCommon('listRetry')} onRetry={() => refetch()} isRetrying={isFetching} className="shrink-0" />
                </div>
            )}

            {/* 同步间隔 */}
            <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between sm:gap-4">
                <div className="flex items-center gap-3 min-w-0">
                    <Clock className="h-5 w-5 shrink-0 text-muted-foreground" />
                    <label htmlFor={intervalId} className="text-sm font-medium sm:whitespace-nowrap">{t('llmSync.syncInterval.label')}</label>
                </div>
                <Input
                    id={intervalId}
                    type="number"
                    min="0"
                    step="1"
                    value={syncInterval}
                    onChange={(e) => setSyncInterval(e.target.value)}
                    onBlur={() => handleSave(SettingKey.SyncLLMInterval, syncInterval, initialSyncInterval.current)}
                    placeholder={t('llmSync.syncInterval.placeholder')}
                    disabled={controlsDisabled}
                    className="w-full sm:w-36 text-base sm:text-sm"
                />
            </div>

            {/* 手动同步 */}
            <div className="flex flex-wrap items-center justify-between gap-3 sm:gap-4">
                <div className="flex flex-col gap-1">
                    <div className="flex items-center gap-3">
                        <RefreshCw className="h-5 w-5 shrink-0 text-muted-foreground" />
                        <span className="text-sm font-medium">{t('llmSync.manualSync.label')}</span>
                    </div>
                    <span className="text-xs text-muted-foreground ml-8">
                        {t('llmSync.lastSync')}: {formatLastSyncTime(lastSyncTime)}
                    </span>
                </div>
                <Button
                    variant="outline"
                    size="sm"
                    onClick={handleManualSync}
                    disabled={syncChannel.isPending}
                    className="rounded-xl"
                >
                    {syncChannel.isPending ? t('llmSync.manualSync.syncing') : t('llmSync.manualSync.button')}
                </Button>
            </div>
        </div>
    );
}
