import { useEffect, useId, useState, useRef } from 'react';
import { useLocale, useTranslations } from 'use-intl';
import { DollarSign, Clock, RefreshCw } from 'lucide-react';
import { Input } from '@/components/ui/input';
import { Button } from '@/components/ui/button';
import { useSettingList, useSetSetting, SettingKey } from '@/api/setting';
import { rateKeys, useUpdateModelPrice, useSyncReport } from '@/api/model';
import { toast } from '@/components/common/Toast';
import { InlineRetry } from '@/components/common/InlineRetry';

export function SettingLLMPrice() {
    const t = useTranslations('setting');
    const tCommon = useTranslations('common');
    const locale = useLocale();
    const intervalId = useId();
    const { data: settings, isError, isFetching, refetch } = useSettingList();
    const setSetting = useSetSetting();
    const controlsDisabled = !settings || setSetting.isPending;
    const updatePrice = useUpdateModelPrice();
    const { data: report } = useSyncReport();
    const price = useTranslations('model');

    const [updateInterval, setUpdateInterval] = useState('');
    const initialUpdateInterval = useRef('');

    useEffect(() => {
        if (settings) {
            const interval = settings.find(s => s.key === SettingKey.ModelInfoUpdateInterval);
            if (interval) {
                queueMicrotask(() => setUpdateInterval(interval.value));
                initialUpdateInterval.current = interval.value;
            }
        }
    }, [settings]);

    const handleSave = (key: string, value: string, initialValue: string) => {
        if (value === initialValue) return;

        setSetting.mutate({ key, value }, {
            onSuccess: () => {
                toast.success(t('saved'));
                initialUpdateInterval.current = value;
            },
            onError: (error) => {
                toast.error(t('saveFailed'), {
                    description: error instanceof Error ? error.message : String(error),
                });
            },
        });
    };

    const handleManualUpdate = () => {
        updatePrice.mutate(undefined, {
            onSuccess: () => {
                toast.success(t('llmPrice.updateSuccess'));
            },
            onError: () => {
                toast.error(t('llmPrice.updateFailed'));
            }
        });
    };

    const formatLastUpdateTime = (timeStr: string | undefined) => {
        if (!timeStr) return t('llmPrice.neverUpdated');
        const date = new Date(timeStr);
        if (date.getFullYear() === 1) return t('llmPrice.neverUpdated');
        return date.toLocaleString(locale);
    };

    return (
        <div className="rounded-3xl border border-border bg-card p-6 space-y-5">
            <h2 className="text-lg font-bold text-card-foreground flex items-center gap-2">
                <DollarSign className="h-5 w-5" />
                {t('llmPrice.title')}
            </h2>

            {isError && (
                <div role="alert" className="flex items-center justify-between gap-2 rounded-2xl border border-destructive/30 bg-destructive/5 px-3 py-2 text-xs text-muted-foreground">
                    <span>{t('loadFailed')}</span>
                    <InlineRetry label={tCommon('listRetry')} onRetry={() => refetch()} isRetrying={isFetching} className="shrink-0" />
                </div>
            )}

            {/* 更新间隔 */}
            <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between sm:gap-4">
                <div className="flex items-center gap-3 min-w-0">
                    <Clock className="h-5 w-5 shrink-0 text-muted-foreground" />
                    <label htmlFor={intervalId} className="text-sm font-medium sm:whitespace-nowrap">{t('llmPrice.updateInterval.label')}</label>
                </div>
                <Input
                    id={intervalId}
                    type="number"
                    min="0"
                    step="1"
                    value={updateInterval}
                    onChange={(e) => setUpdateInterval(e.target.value)}
                    onBlur={() => handleSave(SettingKey.ModelInfoUpdateInterval, updateInterval, initialUpdateInterval.current)}
                    placeholder={t('llmPrice.updateInterval.placeholder')}
                    disabled={controlsDisabled}
                    className="w-full sm:w-36 text-base sm:text-sm"
                />
            </div>

            {/* 手动更新 */}
            <div className="flex flex-wrap items-center justify-between gap-3 sm:gap-4">
                <div className="flex flex-col gap-1">
                    <div className="flex items-center gap-3">
                        <RefreshCw className="h-5 w-5 shrink-0 text-muted-foreground" />
                        <span className="text-sm font-medium">{t('llmPrice.manualUpdate.label')}</span>
                    </div>
                    <span className="text-xs text-muted-foreground ml-8">
                        {t('llmPrice.lastUpdate')}: {formatLastUpdateTime(report?.at)}
                    </span>
                </div>
                <Button
                    variant="outline"
                    size="sm"
                    onClick={handleManualUpdate}
                    disabled={updatePrice.isPending}
                    className="rounded-xl"
                >
                    {updatePrice.isPending ? t('llmPrice.manualUpdate.updating') : t('llmPrice.manualUpdate.button')}
                </Button>
            </div>
            {report?.fetched ? <details className="text-xs text-muted-foreground">
                <summary className="action-row cursor-pointer">models.dev · {price('report', { fetched: report.fetched, changed: report.changes?.length ?? 0, skipped: report.skipped, missing: report.missing })}</summary>
                <div className="scrollbar mt-2 -mb-6 box-content max-h-52 space-y-2 overflow-auto pb-6 tabular-nums">
                    <p>{price('order')}</p>
                    {report.changes?.map(change => <p key={change.name} className="break-words"><strong>{change.name}</strong><br />
                        {rateKeys.map(k => change.before[k]).join(' / ')} → {rateKeys.map(k => change.after[k]).join(' / ')}</p>)}
                </div>
            </details> : null}
        </div>
    );
}
