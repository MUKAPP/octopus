import { useEffect, useId, useMemo, useRef, useState } from 'react';
import { useTranslations } from 'use-intl';
import { Monitor, Globe, Clock, Shield, HelpCircle, X, Filter } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { useSettingList, useSetSetting, SettingKey } from '@/api/setting';
import { toast } from '@/components/common/Toast';
import { InlineRetry } from '@/components/common/InlineRetry';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/animate-ui/components/animate/tooltip';

export function SettingSystem() {
    const t = useTranslations('setting');
    const tCommon = useTranslations('common');
    const proxyUrlId = useId();
    const statsSaveIntervalId = useId();
    const modelFilterId = useId();
    const { data: settings, isError, isFetching, refetch } = useSettingList();
    const setSetting = useSetSetting();
    const controlsDisabled = !settings || setSetting.isPending;

    const [proxyUrl, setProxyUrl] = useState('');
    const [statsSaveInterval, setStatsSaveInterval] = useState('');
    const [modelFilter, setModelFilter] = useState('');
    const [corsAllowOrigins, setCorsAllowOrigins] = useState('');
    const [corsInputValue, setCorsInputValue] = useState('');

    const initialProxyUrl = useRef('');
    const initialStatsSaveInterval = useRef('');
    const initialModelFilter = useRef('');
    const initialCorsAllowOrigins = useRef('');

    useEffect(() => {
        if (settings) {
            const proxy = settings.find(s => s.key === SettingKey.ProxyURL);
            const interval = settings.find(s => s.key === SettingKey.StatsSaveInterval);
            const modelFilterSetting = settings.find(s => s.key === SettingKey.ModelFilter);
            const cors = settings.find(s => s.key === SettingKey.CORSAllowOrigins);
            if (proxy) {
                queueMicrotask(() => setProxyUrl(proxy.value));
                initialProxyUrl.current = proxy.value;
            }
            if (interval) {
                queueMicrotask(() => setStatsSaveInterval(interval.value));
                initialStatsSaveInterval.current = interval.value;
            }
            if (modelFilterSetting) {
                queueMicrotask(() => setModelFilter(modelFilterSetting.value));
                initialModelFilter.current = modelFilterSetting.value;
            }
            if (cors) {
                queueMicrotask(() => setCorsAllowOrigins(cors.value));
                initialCorsAllowOrigins.current = cors.value;
            }
        }
    }, [settings]);

    const handleSave = (key: string, value: string, initialValue: string) => {
        if (value === initialValue) return;

        setSetting.mutate({ key, value }, {
            onSuccess: () => {
                toast.success(t('saved'));
                if (key === SettingKey.ProxyURL) {
                    initialProxyUrl.current = value;
                } else if (key === SettingKey.StatsSaveInterval) {
                    initialStatsSaveInterval.current = value;
                } else if (key === SettingKey.ModelFilter) {
                    initialModelFilter.current = value;
                } else if (key === SettingKey.CORSAllowOrigins) {
                    initialCorsAllowOrigins.current = value;
                }
            },
            onError: (error) => {
                // 所有设置项的保存失败都要可见；此前只有 modelFilter 有提示，其余静默丢弃。
                toast.error(t('saveFailed'), {
                    description: error instanceof Error ? error.message : String(error),
                });
            }
        });
    };

    const corsAllowOriginsList = useMemo(() => {
        const value = corsAllowOrigins.trim();
        if (!value) return [];
        if (value === '*') return ['*'];
        return Array.from(new Set(
            value
                .split(/[,\n，]/)
                .map(item => item.trim())
                .filter(Boolean)
        ));
    }, [corsAllowOrigins]);

    const corsAllowOriginsDisplay = useMemo(
        () => (corsAllowOriginsList.length > 0 ? corsAllowOriginsList.join(', ') : t('corsAllowOrigins.hint')),
        [corsAllowOriginsList, t]
    );

    const saveCorsAllowOrigins = (origins: string[]) => {
        const normalizedOrigins = Array.from(new Set(
            origins
                .map(origin => origin.trim())
                .filter(Boolean)
        ));
        const normalizedValue = normalizedOrigins.includes('*') ? '*' : normalizedOrigins.join(',');
        setCorsAllowOrigins(normalizedValue);
        handleSave(SettingKey.CORSAllowOrigins, normalizedValue, initialCorsAllowOrigins.current);
    };

    const handleAddCorsOrigin = () => {
        const newOrigins = Array.from(new Set(
            corsInputValue
                .split(/[,\n，]/)
                .map(item => item.trim())
                .filter(Boolean)
        ));
        if (newOrigins.length === 0) return;

        if (newOrigins.includes('*')) {
            saveCorsAllowOrigins(['*']);
            setCorsInputValue('');
            return;
        }

        const base = corsAllowOriginsList.includes('*') ? [] : corsAllowOriginsList;
        const merged = Array.from(new Set([...base, ...newOrigins]));
        saveCorsAllowOrigins(merged);
        setCorsInputValue('');
    };

    const handleRemoveCorsOrigin = (originToRemove: string) => {
        const nextOrigins = corsAllowOriginsList.filter(origin => origin !== originToRemove);
        saveCorsAllowOrigins(nextOrigins);
    };

    return (
        <div className="rounded-3xl border border-border bg-card p-6 space-y-5">
            <h2 className="text-lg font-bold text-card-foreground flex items-center gap-2">
                <Monitor className="h-5 w-5" />
                {t('system')}
            </h2>

            {isError && (
                <div role="alert" className="flex items-center justify-between gap-2 rounded-2xl border border-destructive/30 bg-destructive/5 px-3 py-2 text-xs text-muted-foreground">
                    <span>{t('loadFailed')}</span>
                    <InlineRetry label={tCommon('listRetry')} onRetry={() => refetch()} isRetrying={isFetching} className="shrink-0" />
                </div>
            )}

            {/* 代理地址 */}
            <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between sm:gap-4">
                <div className="flex items-center gap-3">
                    <Globe className="h-5 w-5 shrink-0 text-muted-foreground" />
                    <label htmlFor={proxyUrlId} className="text-sm font-medium">{t('proxyUrl.label')}</label>
                </div>
                <Input
                    id={proxyUrlId}
                    value={proxyUrl}
                    onChange={(e) => setProxyUrl(e.target.value)}
                    onBlur={() => handleSave('proxy_url', proxyUrl, initialProxyUrl.current)}
                    placeholder={t('proxyUrl.placeholder')}
                    disabled={controlsDisabled}
                    className="w-full sm:w-48 text-base sm:text-sm"
                />
            </div>

            {/* 统计保存周期 */}
            <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between sm:gap-4">
                <div className="flex items-center gap-3">
                    <Clock className="h-5 w-5 shrink-0 text-muted-foreground" />
                    <label htmlFor={statsSaveIntervalId} className="text-sm font-medium">{t('statsSaveInterval.label')}</label>
                    <Tooltip>
                        <TooltipTrigger asChild>
                            <button
                                type="button"
                                aria-label={t('statsSaveInterval.hint')}
                                className="-m-1 rounded-md p-1 text-muted-foreground outline-hidden transition-colors motion-reduce:transition-none hover:text-foreground focus-visible:ring-[3px] focus-visible:ring-ring/50"
                            >
                                <HelpCircle className="size-4 cursor-help" />
                            </button>
                        </TooltipTrigger>
                        <TooltipContent>
                            {t('statsSaveInterval.hint')}
                        </TooltipContent>
                    </Tooltip>
                </div>
                <Input
                    id={statsSaveIntervalId}
                    type="number"
                    min="1"
                    step="1"
                    value={statsSaveInterval}
                    onChange={(e) => setStatsSaveInterval(e.target.value)}
                    onBlur={() => handleSave('stats_save_interval', statsSaveInterval, initialStatsSaveInterval.current)}
                    placeholder={t('statsSaveInterval.placeholder')}
                    disabled={controlsDisabled}
                    className="w-full sm:w-48 text-base sm:text-sm"
                />
            </div>

            {/* 全局模型过滤 */}
            <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between sm:gap-4">
                <div className="flex items-center gap-3">
                    <Filter className="h-5 w-5 shrink-0 text-muted-foreground" />
                    <label htmlFor={modelFilterId} className="text-sm font-medium">{t('modelFilter.label')}</label>
                    <Tooltip>
                        <TooltipTrigger asChild>
                            <button
                                type="button"
                                aria-label={t('modelFilter.hint')}
                                className="-m-1 rounded-md p-1 text-muted-foreground outline-hidden transition-colors motion-reduce:transition-none hover:text-foreground focus-visible:ring-[3px] focus-visible:ring-ring/50"
                            >
                                <HelpCircle className="size-4 cursor-help" />
                            </button>
                        </TooltipTrigger>
                        <TooltipContent>
                            {t('modelFilter.hint')}
                        </TooltipContent>
                    </Tooltip>
                </div>
                <Input
                    id={modelFilterId}
                    value={modelFilter}
                    onChange={(e) => setModelFilter(e.target.value)}
                    onBlur={() => handleSave(SettingKey.ModelFilter, modelFilter, initialModelFilter.current)}
                    placeholder={t('modelFilter.placeholder')}
                    disabled={controlsDisabled}
                    className="w-full sm:w-48 text-base sm:text-sm"
                />
            </div>

            {/* CORS 跨域白名单 */}
            <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between sm:gap-4">
                <div className="flex items-center gap-3">
                    <Shield className="h-5 w-5 shrink-0 text-muted-foreground" />
                    <span className="text-sm font-medium">{t('corsAllowOrigins.label')}</span>
                    <Tooltip>
                        <TooltipTrigger asChild>
                            <button
                                type="button"
                                aria-label={`${t('corsAllowOrigins.hint')} ${t('corsAllowOrigins.example')}`}
                                className="-m-1 rounded-md p-1 text-muted-foreground outline-hidden transition-colors motion-reduce:transition-none hover:text-foreground focus-visible:ring-[3px] focus-visible:ring-ring/50"
                            >
                                <HelpCircle className="size-4 cursor-help" />
                            </button>
                        </TooltipTrigger>
                        <TooltipContent>
                            {t('corsAllowOrigins.hint')}
                            <br />
                            {t('corsAllowOrigins.example')}
                        </TooltipContent>
                    </Tooltip>
                </div>
                <Popover>
                    <PopoverTrigger asChild>
                        <button
                            type="button"
                            disabled={controlsDisabled}
                            aria-label={t('corsAllowOrigins.label')}
                            className="border-input focus-visible:border-ring focus-visible:ring-ring/50 w-full sm:w-48 min-h-9 rounded-xl border bg-transparent dark:bg-background/50 px-3 py-2 text-left text-sm shadow-xs transition-[color,box-shadow] motion-reduce:transition-none outline-hidden focus-visible:ring-[3px] disabled:pointer-events-none disabled:opacity-50"
                            title={corsAllowOriginsDisplay}
                        >
                            <span className={`block overflow-hidden text-ellipsis whitespace-nowrap ${corsAllowOriginsList.length === 0 ? 'text-muted-foreground' : ''}`}>
                                {corsAllowOriginsDisplay}
                            </span>
                        </button>
                    </PopoverTrigger>
                    <PopoverContent className="w-72 space-y-2 p-3 shadow-xl">
                        <div className="flex gap-1.5">
                            <Input
                                value={corsInputValue}
                                onChange={(e) => setCorsInputValue(e.target.value)}
                                onKeyDown={(e) => {
                                    if (e.key === 'Enter') {
                                        e.preventDefault();
                                        handleAddCorsOrigin();
                                    }
                                }}
                                placeholder={t('corsAllowOrigins.example')}
                                aria-label={t('corsAllowOrigins.label')}
                                className="h-9 flex-1 text-base sm:text-sm rounded-xl"
                                autoFocus
                            />
                            <Button
                                type="button"
                                size="sm"
                                className="h-9 shrink-0 rounded-xl"
                                onClick={handleAddCorsOrigin}
                                disabled={!corsInputValue.trim()}
                            >
                                {t('corsAllowOrigins.add')}
                            </Button>
                        </div>
                        <div className="scrollbar max-h-48 space-y-1 overflow-y-auto">
                            {corsAllowOriginsList.length > 0 && (
                                corsAllowOriginsList.map((origin) => (
                                    <div key={origin} className="flex items-center justify-between gap-2 rounded-xl border border-border/60 px-2 py-1">
                                        <span className="break-all text-xs leading-5">{origin}</span>
                                        <button
                                            type="button"
                                            onClick={() => handleRemoveCorsOrigin(origin)}
                                            className="focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring size-7 flex shrink-0 items-center justify-center rounded-md text-muted-foreground transition-colors motion-reduce:transition-none hover:text-destructive"
                                            aria-label={t('corsAllowOrigins.removeOrigin', { origin })}
                                        >
                                            <X className="size-4" />
                                        </button>
                                    </div>
                                ))
                            )}
                        </div>
                    </PopoverContent>
                </Popover>
            </div>
        </div>
    );
}
