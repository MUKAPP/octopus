import { useCallback, useId, useMemo, useState } from 'react';
import { useLocale, useTranslations } from 'use-intl';
import { KeyRound, Plus, Loader2, Trash2, Check, X, Info, CalendarDays, Pencil, Maximize2 } from 'lucide-react';
import { motion, AnimatePresence, useReducedMotion } from 'motion/react';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Calendar } from '@/components/ui/calendar';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Switch } from '@/components/ui/switch';
import { Badge } from '@/components/ui/badge';
import {
    MorphingDialog,
    MorphingDialogContainer,
    MorphingDialogContent,
    MorphingDialogOverlayLayer,
    MorphingDialogTrigger,
} from '@/components/ui/morphing-dialog';
import { useMorphingDialog } from '@/components/ui/morphing-dialog-context';
import {
    useAPIKeyList,
    useCreateAPIKey,
    useUpdateAPIKey,
    useDeleteAPIKey,
    type APIKey,
} from '@/api/apikey';
import { useGroupList } from '@/api/group';
import { useStatsAPIKey } from '@/api/stats';
import { cn, formatMoneyText } from '@/lib/utils';
import { toast } from '@/components/common/Toast';
import { CopyIconButton } from '@/components/common/CopyButton';
import { InlineRetry } from '@/components/common/InlineRetry';
import { ProgressiveBlurCard } from '@/components/common/ProgressiveBlurCard';
import type { ApiError } from '@/api/client';
import { SPRING } from '@/lib/animations/fluid-transitions';
import { SettingDialogHeader } from './SettingDialogHeader';

function toExpireAt(date: Date, time: string): number {
    const t = /^\d{2}:\d{2}$/.test(time) ? time : '00:00';
    const [hh, mm] = t.split(':').map(Number);
    const d = new Date(date.getFullYear(), date.getMonth(), date.getDate(), hh, mm, 0);
    // 返回 Unix 时间戳（秒）
    return Math.floor(d.getTime() / 1000);
}

function parseExpireDate(expireAt?: number): Date | undefined {
    if (!expireAt) return undefined;
    // 从 Unix 时间戳（秒）转换为 Date
    const d = new Date(expireAt * 1000);
    return isNaN(d.getTime()) ? undefined : d;
}

function normalizeHHmm(input: string): string {
    const cleaned = input.replace(/[^\d:]/g, '');
    const parts = cleaned.includes(':') ? cleaned.split(':') : [cleaned.slice(0, 2), cleaned.slice(2, 4)];
    const hh = Math.min(23, Math.max(0, parseInt(parts[0] || '0', 10)));
    const mm = Math.min(59, Math.max(0, parseInt(parts[1] || '0', 10)));
    return `${hh.toString().padStart(2, '0')}:${mm.toString().padStart(2, '0')}`;
}

function normalizeMoneyInput(input: string): string {
    const cleaned = input.replace(/[^\d.]/g, '');
    const [intPart, ...rest] = cleaned.split('.');
    return rest.length > 0 ? `${intPart}.${rest.join('').slice(0, 6)}` : intPart;
}

function toggleModel(current: string | undefined, model: string): string | undefined {
    const models = current ? current.split(',').filter(Boolean) : [];
    const next = models.includes(model)
        ? models.filter((m) => m !== model)
        : [...models, model];
    return next.length ? next.join(',') : undefined;
}

function hasModel(supported: string | undefined, model: string): boolean {
    return supported ? supported.split(',').includes(model) : false;
}

type APIKeyFormData = Omit<APIKey, 'id'>;

interface APIKeyFormProps {
    header: React.ReactNode;
    apiKey?: APIKey;
    isPending: boolean;
    submitLabel: string;
    onSubmit: (data: APIKeyFormData) => void;
    onClose: () => void;
}

function APIKeyForm({ header, apiKey, isPending, submitLabel, onSubmit, onClose }: APIKeyFormProps) {
    const t = useTranslations('setting');
    const locale = useLocale();
    const { data: groups, isLoading: groupsLoading, error: groupsError } = useGroupList();
    const groupsReady = groups !== undefined && !groupsError;

    const [form, setForm] = useState<APIKeyFormData>(() => ({
        name: apiKey?.name ?? '',
        api_key: apiKey?.api_key ?? '',
        enabled: apiKey?.enabled ?? true,
        expire_at: apiKey?.expire_at,
        max_cost: apiKey?.max_cost,
        max_concurrency: apiKey?.max_concurrency ?? 0,
        supported_models: apiKey?.supported_models,
    }));
    const [maxCostInput, setMaxCostInput] = useState(() =>
        apiKey?.max_cost != null ? String(apiKey.max_cost) : ''
    );
    const [maxConcurrencyInput, setMaxConcurrencyInput] = useState(() =>
        apiKey?.max_concurrency ? String(apiKey.max_concurrency) : ''
    );
    const [maxConcurrencyError, setMaxConcurrencyError] = useState(false);
    const maxConcurrencyId = useId();
    const maxConcurrencyHintId = useId();
    const maxConcurrencyErrorId = useId();
    const modelsLabelId = useId();
    const modelsHintId = useId();
    const modelsStatusId = useId();
    const [expireTime, setExpireTime] = useState(() => {
        if (apiKey?.expire_at) {
            const d = new Date(apiKey.expire_at * 1000);
            if (!isNaN(d.getTime())) {
                return `${d.getHours().toString().padStart(2, '0')}:${d.getMinutes().toString().padStart(2, '0')}`;
            }
        }
        return '00:00';
    });
    const [expireOpen, setExpireOpen] = useState(false);

    const availableModels = useMemo(() => {
        const names = (groups ?? []).map((g) => g.name).filter(Boolean);
        return Array.from(new Set(names)).sort((a, b) => a.localeCompare(b));
    }, [groups]);
    const savedModels = useMemo(() =>
        apiKey?.supported_models?.split(',').filter(Boolean) ?? [],
    [apiKey?.supported_models]);
    const selectedModels = useMemo(() =>
        form.supported_models?.split(',').filter(Boolean) ?? [],
    [form.supported_models]);
    const modelOptions = useMemo(() => {
        const availableNames = new Set(availableModels);
        return Array.from(new Set([...availableModels, ...savedModels, ...selectedModels]))
            .sort((a, b) => a.localeCompare(b))
            .map((name) => ({
                name,
                checked: hasModel(form.supported_models, name),
                unavailable: groupsReady && !availableNames.has(name),
            }));
    }, [availableModels, savedModels, selectedModels, form.supported_models, groupsReady]);
    const hasUnavailableModels = modelOptions.some(({ checked, unavailable }) => checked && unavailable);

    const expireDate = parseExpireDate(form.expire_at);
    const neverExpire = !form.expire_at;
    const isUnlimitedCost = maxCostInput.trim() === '';
    const isUnlimitedConcurrency = maxConcurrencyInput.trim() === '' || Number(maxConcurrencyInput) === 0;

    const expireLabel = neverExpire
        ? t('apiKey.form.neverExpire')
        : expireDate
            ? expireDate.toLocaleDateString(locale)
            : t('apiKey.form.selectDate');

    const updateForm = useCallback((updater: Partial<APIKeyFormData>) => {
        setForm((prev) => ({ ...prev, ...updater }));
    }, []);

    const handleSelectDate = useCallback((d: Date | undefined) => {
        if (d) {
            updateForm({ expire_at: toExpireAt(d, expireTime) });
            setExpireOpen(false);
        } else {
            updateForm({ expire_at: undefined });
        }
    }, [updateForm, expireTime]);

    const handleTimeBlur = useCallback(() => {
        if (!expireDate) return;
        const normalized = normalizeHHmm(expireTime);
        setExpireTime(normalized);
        updateForm({ expire_at: toExpireAt(expireDate, normalized) });
    }, [expireDate, expireTime, updateForm]);

    const handleToggleNeverExpire = useCallback(() => {
        if (neverExpire) {
            updateForm({ expire_at: toExpireAt(new Date(), expireTime) });
        } else {
            updateForm({ expire_at: undefined });
            setExpireOpen(false);
        }
    }, [neverExpire, expireTime, updateForm]);

    const handleMaxCostChange = useCallback((val: string) => {
        const normalized = normalizeMoneyInput(val);
        setMaxCostInput(normalized);
        const num = parseFloat(normalized);
        updateForm({ max_cost: Number.isFinite(num) ? num : undefined });
    }, [updateForm]);

    const handleClearMaxCost = useCallback(() => {
        setMaxCostInput('');
        updateForm({ max_cost: undefined });
    }, [updateForm]);

    const handleMaxConcurrencyChange = useCallback((val: string) => {
        setMaxConcurrencyError(false);
        setMaxConcurrencyInput(val);
    }, []);

    const handleClearMaxConcurrency = useCallback(() => {
        setMaxConcurrencyError(false);
        setMaxConcurrencyInput('');
        updateForm({ max_concurrency: 0 });
    }, [updateForm]);

    const handleSubmit = useCallback((e: React.FormEvent) => {
        e.preventDefault();
        if (!form.name.trim()) return;
        const trimmed = maxConcurrencyInput.trim();
        const maxConcurrency = trimmed === '' ? 0 : Number(trimmed);
        if (!Number.isSafeInteger(maxConcurrency) || maxConcurrency < 0) {
            setMaxConcurrencyError(true);
            return;
        }
        onSubmit({ ...form, max_concurrency: maxConcurrency });
    }, [form, maxConcurrencyInput, onSubmit]);

    return (
        <form onSubmit={handleSubmit} className="flex min-h-0 min-w-0 flex-1 flex-col">
            <div className="scrollbar min-h-0 flex-1 scroll-pt-19 overflow-y-auto overscroll-contain px-5 pb-3">
                {header}
                <div className="grid grid-cols-1 gap-2 pt-1">
                    <label className="grid grid-cols-1 gap-1 text-xs text-muted-foreground">
                        {t('apiKey.form.name')}
                        <Input
                            type="text"
                            value={form.name}
                            onChange={(e) => updateForm({ name: e.target.value })}
                            className="h-9 text-base sm:text-sm rounded-xl"
                            disabled={isPending}
                            required
                        />
                    </label>

                    <label className="grid grid-cols-1 gap-1 text-xs text-muted-foreground">
                        {t('apiKey.form.value')}
                        <Input
                            type="text"
                            value={form.api_key}
                            onChange={(e) => updateForm({ api_key: e.target.value })}
                            placeholder={t('apiKey.form.valuePlaceholder')}
                            className="h-9 text-base sm:text-sm rounded-xl"
                            disabled={isPending}
                        />
                    </label>

                    <div className="grid grid-cols-1 gap-1 text-xs text-muted-foreground">
                        {t('apiKey.form.maxCost')}
                        <div className="flex items-center gap-2">
                            <div className="relative min-w-0 flex-1">
                                <span className="absolute left-3 top-1/2 -translate-y-1/2 text-sm text-muted-foreground">$</span>
                                <Input
                                    type="text"
                                    inputMode="decimal"
                                    placeholder={t('apiKey.form.maxCostPlaceholder')}
                                    value={maxCostInput}
                                    onChange={(e) => handleMaxCostChange(e.target.value)}
                                    aria-label={t('apiKey.form.maxCost')}
                                    className="h-9 text-base sm:text-sm rounded-xl pl-7"
                                    disabled={isPending}
                                />
                            </div>
                            <button
                                type="button"
                                onClick={handleClearMaxCost}
                                disabled={isPending}
                                aria-pressed={isUnlimitedCost}
                                className={cn("pressable focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring", 'h-9 px-3 rounded-xl border text-sm shrink-0',
                                    isUnlimitedCost
                                        ? 'bg-primary text-primary-foreground border-primary/30'
                                        : 'border-border bg-muted/20 text-foreground hover:bg-muted/30',
                                    isPending && 'opacity-50 cursor-not-allowed'
                                )}
                            >
                                {t('apiKey.form.unlimited')}
                            </button>
                        </div>
                    </div>

                    <div className="grid grid-cols-1 gap-1 text-xs text-muted-foreground">
                        <label htmlFor={maxConcurrencyId}>{t('apiKey.form.maxConcurrency')}</label>
                        <div className="flex items-center gap-2">
                            <Input
                                id={maxConcurrencyId}
                                type="number"
                                inputMode="numeric"
                                min={0}
                                step={1}
                                max={Number.MAX_SAFE_INTEGER}
                                value={maxConcurrencyInput}
                                onChange={(e) => handleMaxConcurrencyChange(e.target.value)}
                                aria-invalid={maxConcurrencyError}
                                aria-describedby={maxConcurrencyError ? `${maxConcurrencyErrorId} ${maxConcurrencyHintId}` : maxConcurrencyHintId}
                                className="h-9 text-base sm:text-sm rounded-xl flex-1"
                                disabled={isPending}
                            />
                            <button
                                type="button"
                                onClick={handleClearMaxConcurrency}
                                disabled={isPending}
                                aria-pressed={isUnlimitedConcurrency}
                                className={cn("pressable focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring", 'h-9 px-3 rounded-xl border text-sm shrink-0',
                                    isUnlimitedConcurrency
                                        ? 'bg-primary text-primary-foreground border-primary/30'
                                        : 'border-border bg-muted/20 text-foreground hover:bg-muted/30',
                                    isPending && 'opacity-50 cursor-not-allowed'
                                )}
                            >
                                {t('apiKey.form.unlimited')}
                            </button>
                        </div>
                        {maxConcurrencyError && (
                            <div id={maxConcurrencyErrorId} role="alert" className="text-[11px] text-destructive">
                                {t('apiKey.form.maxConcurrencyInvalid')}
                            </div>
                        )}
                        <div id={maxConcurrencyHintId} className="text-[11px] text-muted-foreground/80">{t('apiKey.form.maxConcurrencyHint')}</div>
                    </div>

                    <div className="grid grid-cols-1 gap-1 text-xs text-muted-foreground">
                        {t('apiKey.form.expireAt')}
                        <div className="flex flex-wrap items-center gap-2 relative">
                            <Popover
                                open={expireOpen && !neverExpire}
                                onOpenChange={setExpireOpen}
                            >
                                <PopoverTrigger asChild>
                                    <button
                                        type="button"
                                        disabled={isPending || neverExpire}
                                        aria-label={t('apiKey.form.expireAt')}
                                        className="pressable focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring h-9 min-w-[140px] flex-1 flex items-center justify-between gap-2 rounded-xl border border-input bg-transparent dark:bg-background/50 px-3 text-sm text-foreground enabled:hover:border-primary/55 enabled:hover:bg-primary/5 disabled:opacity-50"
                                    >
                                        <span className="truncate">{expireLabel}</span>
                                        <CalendarDays className="size-4 text-muted-foreground shrink-0" aria-hidden="true" />
                                    </button>
                                </PopoverTrigger>
                                <PopoverContent
                                    align="start"
                                    side="bottom"
                                    sideOffset={8}
                                    className="z-[70] w-fit max-h-(--radix-popover-content-available-height) overflow-y-auto scrollbar border-border/60 shadow-xl p-0"
                                >
                                    <Calendar
                                        mode="single"
                                        selected={expireDate}
                                        onSelect={handleSelectDate}
                                        disabled={isPending}
                                        classNames={{ today: '' }}
                                    />
                                </PopoverContent>
                            </Popover>

                            <Input
                                type="text"
                                value={expireTime}
                                onChange={(e) => setExpireTime(e.target.value.replace(/[^\d:]/g, '').slice(0, 5))}
                                onBlur={handleTimeBlur}
                                aria-label={t('apiKey.form.expireAt')}
                                className="h-9 w-[92px] text-base sm:text-sm rounded-xl"
                                disabled={isPending || neverExpire || !expireDate}
                                inputMode="numeric"
                                placeholder="HH:mm"
                            />

                            <button
                                type="button"
                                onClick={handleToggleNeverExpire}
                                disabled={isPending}
                                aria-pressed={neverExpire}
                                className={cn("pressable focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring", 'h-9 px-3 rounded-xl border text-sm whitespace-nowrap shrink-0',
                                    neverExpire
                                        ? 'bg-primary text-primary-foreground border-primary/30'
                                        : 'border-border bg-muted/20 text-foreground hover:bg-muted/30',
                                    isPending && 'opacity-50 cursor-not-allowed'
                                )}
                            >
                                {t('apiKey.form.neverExpire')}
                            </button>
                        </div>
                    </div>

                    <div
                        className="grid grid-cols-1 gap-1"
                        role="group"
                        aria-labelledby={modelsLabelId}
                        aria-describedby={`${modelsHintId}${groupsError || hasUnavailableModels ? ` ${modelsStatusId}` : ''}`}
                    >
                        <div id={modelsLabelId} className="text-xs text-muted-foreground">{t('apiKey.form.supportedModels')}</div>
                        <div className="max-h-40 overflow-auto rounded-xl p-2 scrollbar">
                            {(groupsLoading || groups === undefined) && !groupsError && (
                                <div className="flex justify-center py-2">
                                    <Loader2 className="size-4 animate-spin motion-reduce:animate-none" role="status" aria-label={t('apiKey.form.modelsLoading')} />
                                </div>
                            )}
                            {groupsReady && modelOptions.length === 0 ? (
                                <div className="text-xs text-muted-foreground py-2 text-center">
                                    {t('apiKey.form.noModels')}
                                </div>
                            ) : (
                                <div className="flex flex-wrap gap-2">
                                    {modelOptions.map(({ name, checked, unavailable }) => (
                                        <button
                                            key={name}
                                            type="button"
                                            disabled={isPending || !groupsReady}
                                            aria-pressed={checked}
                                            onClick={() => updateForm({ supported_models: toggleModel(form.supported_models, name) })}
                                            className="pressable flex self-center focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring max-w-full rounded-full text-left enabled:hover:ring-2 enabled:hover:ring-primary/25 disabled:opacity-50"
                                        >
                                            <Badge
                                                variant={unavailable ? 'outline' : checked ? 'default' : 'outline'}
                                                className={cn( 'max-w-full whitespace-normal select-none',
                                                    unavailable
                                                        ? 'border-amber-500/40 text-amber-600 dark:text-amber-400'
                                                        : !checked && 'bg-background/40 hover:bg-background/70',
                                                    unavailable && checked && 'bg-amber-500/10'
                                                )}
                                            >
                                                {unavailable && checked && <Check className="size-3 shrink-0" aria-hidden="true" />}
                                                <span className="min-w-0 break-all whitespace-pre-wrap">{name}</span>
                                                {unavailable && <span className="shrink-0">{t('apiKey.form.unavailableModel')}</span>}
                                            </Badge>
                                        </button>
                                    ))}
                                </div>
                            )}
                        </div>
                        {groupsError ? (
                            <div id={modelsStatusId} role="alert" className="text-[11px] text-destructive">
                                {t('apiKey.form.modelsLoadFailed')}
                            </div>
                        ) : hasUnavailableModels && (
                            <div id={modelsStatusId} role="status" className="text-[11px] text-amber-600 dark:text-amber-400">
                                {t('apiKey.form.unavailableModelsHint')}
                            </div>
                        )}
                        <div id={modelsHintId} className="text-[11px] text-muted-foreground/80">{t('apiKey.form.modelsHint')}</div>
                    </div>

                    <div className="flex items-center justify-between pt-1">
                        <span className="text-xs text-muted-foreground">{t('apiKey.form.enabled')}</span>
                        <Switch
                            checked={form.enabled ?? true}
                            onCheckedChange={(checked) => updateForm({ enabled: checked })}
                            disabled={isPending}
                            aria-label={t('apiKey.form.enabled')}
                        />
                    </div>
                </div>
            </div>

            <div className="mx-5 flex shrink-0 gap-2 border-t border-border/50 pt-4">
                <Button
                    type="button"
                    variant="secondary"
                    onClick={onClose}
                    disabled={isPending}
                    className="h-10 flex-1"
                >
                    <X className="size-4" aria-hidden="true" />
                    {t('apiKey.form.cancel')}
                </Button>
                <Button
                    type="submit"
                    disabled={isPending || !form.name.trim()}
                    className="h-10 flex-1"
                >
                    {isPending ? <Loader2 className="size-4 animate-spin motion-reduce:animate-none" aria-hidden="true" /> : <Check className="size-4" aria-hidden="true" />}
                    {submitLabel}
                </Button>
            </div>
        </form>
    );
}

function APIKeyFormOverlay({
    layoutId,
    title,
    apiKey,
    isPending,
    submitLabel,
    onSubmit,
    onClose,
}: {
    layoutId?: string;
    title: string;
    apiKey?: APIKey;
    isPending: boolean;
    submitLabel: string;
    onSubmit: (data: APIKeyFormData) => void;
    onClose: () => void;
}) {
    const titleId = useId();

    return (
        <MorphingDialogOverlayLayer
            layoutId={layoutId}
            transition={SPRING.morph}
            ariaLabelledBy={titleId}
            dismissOnClickOutside={!isPending}
            onClose={() => { if (!isPending) onClose(); }}
            panelClassName="api-key-form-panel flex w-full max-w-[420px] flex-col overflow-hidden pb-5"
        >
            <APIKeyForm
                header={<SettingDialogHeader titleId={titleId} title={title} onClose={onClose} disabled={isPending} />}
                apiKey={apiKey}
                isPending={isPending}
                submitLabel={submitLabel}
                onSubmit={onSubmit}
                onClose={onClose}
            />
        </MorphingDialogOverlayLayer>
    );
}

function APIKeyStatsCard({
    layoutId,
    apiKey,
    onClose,
}: {
    layoutId?: string;
    apiKey: APIKey;
    onClose: () => void;
}) {
    const t = useTranslations('setting');
    const titleId = useId();
    const { data: statsList = [], isLoading } = useStatsAPIKey();
    const stats = useMemo(() => statsList.find((s) => s.api_key_id === apiKey.id), [statsList, apiKey.id]);

    return (
        <MorphingDialogOverlayLayer
            layoutId={layoutId}
            transition={SPRING.morph}
            ariaLabelledBy={titleId}
            onClose={onClose}
            panelClassName="w-full max-w-[320px] scroll-pt-17 overscroll-contain px-5 pb-5"
        >
            <SettingDialogHeader titleId={titleId} title={apiKey.name} onClose={onClose} compact />
            <div className="[overflow-wrap:anywhere]">
                {isLoading && statsList.length === 0 ? (
                    <div className="flex justify-center py-2">
                        <Loader2 className="size-4 animate-spin motion-reduce:animate-none text-muted-foreground" role="status" aria-label={t('loading')} />
                    </div>
                ) : !stats ? (
                    <div className="text-sm text-muted-foreground">{t('apiKey.stats.noData')}</div>
                ) : (
                    <div className="grid grid-cols-2 gap-3 text-sm">
                        <div className="rounded-lg bg-muted/40 p-3">
                            <div className="text-xs text-muted-foreground">{t('apiKey.stats.inputToken')}</div>
                            <div className="font-medium tabular-nums">
                                {stats.input_token.formatted.value}
                                {stats.input_token.formatted.unit}
                            </div>
                        </div>
                        <div className="rounded-lg bg-muted/40 p-3">
                            <div className="text-xs text-muted-foreground">{t('apiKey.stats.outputToken')}</div>
                            <div className="font-medium tabular-nums">
                                {stats.output_token.formatted.value}
                                {stats.output_token.formatted.unit}
                            </div>
                        </div>
                        <div className="rounded-lg bg-muted/40 p-3">
                            <div className="text-xs text-muted-foreground">{t('apiKey.stats.inputCost')}</div>
                            <div className="font-medium tabular-nums">
                                {formatMoneyText(stats.input_cost)}
                            </div>
                        </div>
                        <div className="rounded-lg bg-muted/40 p-3">
                            <div className="text-xs text-muted-foreground">{t('apiKey.stats.outputCost')}</div>
                            <div className="font-medium tabular-nums">
                                {formatMoneyText(stats.output_cost)}
                            </div>
                        </div>
                        <div className="rounded-lg bg-muted/40 p-3">
                            <div className="text-xs text-muted-foreground">{t('apiKey.stats.requestSuccess')}</div>
                            <div className="font-medium tabular-nums">
                                {stats.request_success.formatted.value}
                                {stats.request_success.formatted.unit}
                            </div>
                        </div>
                        <div className="rounded-lg bg-muted/40 p-3">
                            <div className="text-xs text-muted-foreground">{t('apiKey.stats.requestFailed')}</div>
                            <div className="font-medium tabular-nums">
                                {stats.request_failed.formatted.value}
                                {stats.request_failed.formatted.unit}
                            </div>
                        </div>
                    </div>
                )}
            </div>
        </MorphingDialogOverlayLayer>
    );
}

function APIKeyKeyItem({
    apiKey,
    statsLayoutId,
    editLayoutId,
    deleteLayoutId,
    isViewingStats,
    isEditing,
    onViewStats,
    onEdit,
    onDelete,
    isDeleting,
}: {
    apiKey: APIKey;
    statsLayoutId: string;
    editLayoutId: string;
    deleteLayoutId: string;
    isViewingStats: boolean;
    isEditing: boolean;
    onViewStats: () => void;
    onEdit: () => void;
    onDelete: () => void;
    isDeleting: boolean;
}) {
    const t = useTranslations('setting');
    const tCommon = useTranslations('common');
    const shouldReduceMotion = useReducedMotion() ?? false;
    const [confirmDelete, setConfirmDelete] = useState(false);

    return (
        <motion.div
            layout={!shouldReduceMotion}
            initial={shouldReduceMotion ? { opacity: 0 } : { opacity: 0, scale: 0.95 }}
            animate={shouldReduceMotion ? { opacity: 1 } : { opacity: 1, scale: 1 }}
            exit={shouldReduceMotion ? { opacity: 0 } : { opacity: 0, scale: 0.95, transition: { duration: 0.2 } }}
            transition={shouldReduceMotion ? { duration: 0.12 } : SPRING.listItem}
            className="group relative flex items-center justify-between gap-3 p-3 rounded-xl bg-muted/50 overflow-hidden origin-top"
        >
            <span className="text-sm font-medium truncate">{apiKey.name}</span>

            <div className="flex items-center gap-1.5">
                {isViewingStats ? (
                    <div aria-hidden="true" className="size-8 shrink-0 invisible pointer-events-none" />
                ) : (
                    <motion.button
                        type="button"
                        layoutId={shouldReduceMotion ? undefined : statsLayoutId}
                        layoutDependency={false}
                        transition={SPRING.morph}
                        onClick={onViewStats}
                        className="pressable focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring flex size-8 items-center justify-center rounded-lg bg-muted/60 text-muted-foreground hover:bg-muted hover:text-foreground"
                        aria-label={tCommon('stats')}
                        title={tCommon('stats')}
                    >
                        <Info className="size-4" />
                    </motion.button>
                )}
                {isEditing ? (
                    <div aria-hidden="true" className="size-8 shrink-0 invisible pointer-events-none" />
                ) : (
                    <motion.button
                        type="button"
                        layoutId={shouldReduceMotion ? undefined : editLayoutId}
                        layoutDependency={false}
                        transition={SPRING.morph}
                        onClick={onEdit}
                        className="pressable focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring flex size-8 items-center justify-center rounded-lg bg-muted/60 text-muted-foreground hover:bg-muted hover:text-foreground"
                        aria-label={tCommon('edit')}
                        title={tCommon('edit')}
                    >
                        <Pencil className="size-4" />
                    </motion.button>
                )}
                <CopyIconButton
                    text={apiKey.api_key}
                    className="flex size-8 items-center justify-center rounded-lg bg-primary/10 text-primary hover:bg-primary hover:text-primary-foreground"
                    copyIconClassName="size-4"
                    checkIconClassName="size-4"
                />

                {!confirmDelete && (
                    <motion.button
                        type="button"
                        layoutId={shouldReduceMotion ? undefined : deleteLayoutId}
                        layoutDependency={false}
                        onClick={() => setConfirmDelete(true)}
                        className="pressable focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring flex size-8 items-center justify-center rounded-lg bg-destructive/10 text-destructive hover:bg-destructive hover:text-destructive-foreground"
                        aria-label={t('apiKey.form.delete')}
                        title={t('apiKey.form.delete')}
                    >
                        <Trash2 className="size-4" />
                    </motion.button>
                )}
            </div>

            <AnimatePresence>
                {confirmDelete && (
                    <motion.div
                        layoutId={shouldReduceMotion ? undefined : deleteLayoutId}
                        layoutDependency={true}
                        className="absolute inset-0 flex items-center justify-center gap-2 bg-destructive p-3 rounded-xl"
                        transition={shouldReduceMotion ? { duration: 0.12 } : SPRING.morph}
                    >
                        <button
                            type="button"
                            onClick={() => setConfirmDelete(false)}
                            aria-label={t('apiKey.form.cancel')}
                            className="pressable focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring flex size-8 items-center justify-center rounded-lg bg-destructive-foreground/20 text-destructive-foreground hover:bg-destructive-foreground/30"
                        >
                            <X className="size-4" />
                        </button>
                        <button
                            type="button"
                            onClick={onDelete}
                            disabled={isDeleting}
                            className="pressable focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring flex-1 h-8 flex items-center justify-center gap-1.5 rounded-lg bg-destructive-foreground text-destructive text-sm font-medium enabled:hover:bg-destructive-foreground/90 disabled:opacity-50"
                        >
                            <Trash2 className="size-3.5" />
                            {isDeleting ? '...' : t('apiKey.form.confirm')}
                        </button>
                    </motion.div>
                )}
            </AnimatePresence>
        </motion.div>
    );
}

function APIKeyPanelBase({
    idPrefix,
    containerClassName,
    listClassName,
    renderHeaderExtra,
}: {
    idPrefix: string;
    containerClassName: string;
    listClassName: string;
    renderHeaderExtra?: (ctx: {
        disabled: boolean;
        onCloseAllOverlays: () => void;
    }) => React.ReactNode;
}) {
    const t = useTranslations('setting');
    const tCommon = useTranslations('common');
    const shouldReduceMotion = useReducedMotion() ?? false;
    const { data: apiKeys, isLoading: apiKeysLoading, isFetching: apiKeysFetching, error: apiKeysError, refetch: refetchApiKeys } = useAPIKeyList();
    // 预热统计与分组查询缓存，避免打开统计/编辑弹层后数据到达引起高度中途跳变。
    useStatsAPIKey();
    useGroupList();
    const createAPIKey = useCreateAPIKey();
    const updateAPIKey = useUpdateAPIKey();
    const deleteAPIKey = useDeleteAPIKey();

    const instanceId = useId();
    const addLayoutId = `add-btn-${idPrefix}-${instanceId}`;
    const statsPrefix = `${idPrefix}-stats-${instanceId}`;
    const editPrefix = `${idPrefix}-edit-${instanceId}`;
    const deletePrefix = `${idPrefix}-delete-${instanceId}-`;

    const [isAdding, setIsAdding] = useState(false);
    const [viewingStats, setViewingStats] = useState<{ apiKey: APIKey; layoutId: string } | null>(null);
    const [editingKey, setEditingKey] = useState<{ apiKey: APIKey; layoutId: string } | null>(null);
    const [deletingId, setDeletingId] = useState<number | null>(null);

    const sortedApiKeys = useMemo(() => {
        if (!apiKeys) return [];
        return [...apiKeys].sort((a, b) => a.id - b.id);
    }, [apiKeys]);

    const handleDelete = useCallback((id: number) => {
        setDeletingId(id);
        deleteAPIKey.mutate(id, {
            onSuccess: () => {
                toast.success(t('apiKey.toast.deleteSuccess'));
            },
            onError: (error) => {
                const msg = (error as unknown as ApiError)?.message;
                toast.error(t('apiKey.toast.deleteError'), { description: msg });
            },
            onSettled: () => setDeletingId((cur) => (cur === id ? null : cur)),
        });
    }, [deleteAPIKey, t]);

    const closeAllOverlays = useCallback(() => {
        setIsAdding(false);
        setViewingStats(null);
        setEditingKey(null);
    }, []);

    const disabledHeaderActions = createAPIKey.isPending || isAdding || !!viewingStats || !!editingKey;

    const handleCreate = useCallback((data: APIKeyFormData) => {
        createAPIKey.mutate(data, {
            onSuccess: () => {
                toast.success(t('apiKey.toast.createSuccess'));
                setIsAdding(false);
            },
            onError: (error) => {
                const msg = (error as unknown as ApiError)?.message;
                toast.error(t('apiKey.toast.createError'), { description: msg });
            },
        });
    }, [createAPIKey, t]);

    const handleUpdate = useCallback((apiKey: APIKey, data: APIKeyFormData) => {
        updateAPIKey.mutate({ id: apiKey.id, ...data }, {
            onSuccess: () => {
                toast.success(t('apiKey.toast.updateSuccess'));
                setEditingKey(null);
            },
            onError: (error) => {
                const msg = (error as unknown as ApiError)?.message;
                toast.error(t('apiKey.toast.updateError'), { description: msg });
            },
        });
    }, [t, updateAPIKey]);

    return (
        <div className={containerClassName}>
            <div className={cn('scrollbar flex min-h-0 scroll-pt-20 flex-col overflow-y-auto px-6 pb-6', listClassName)}>
                <div className="sticky top-0 z-10 -mx-6 mb-5 flex shrink-0 items-center justify-between gap-3 px-6 pt-6">
                    <ProgressiveBlurCard />
                    <h2 className="text-lg font-bold text-card-foreground flex items-center gap-2">
                        <KeyRound className="h-5 w-5" />
                        {t('apiKey.title')}
                    </h2>
                    <div className="flex items-center gap-2">
                        {isAdding ? (
                            <div aria-hidden="true" className="h-9 w-9 shrink-0 invisible pointer-events-none" />
                        ) : (
                            <motion.button
                                layoutId={shouldReduceMotion ? undefined : addLayoutId}
                                layoutDependency={false}
                                transition={SPRING.morph}
                                type="button"
                                onClick={() => setIsAdding(true)}
                                disabled={disabledHeaderActions}
                                className="pressable focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring h-9 w-9 flex items-center justify-center rounded-lg bg-muted/60 text-muted-foreground enabled:hover:bg-muted disabled:opacity-50"
                                aria-label={t('apiKey.add')}
                                title={t('apiKey.add')}
                            >
                                <Plus className="size-4" />
                            </motion.button>
                        )}
                        {renderHeaderExtra?.({ disabled: disabledHeaderActions, onCloseAllOverlays: closeAllOverlays })}
                    </div>
                </div>

                <AnimatePresence>
                    {isAdding && (
                        <APIKeyFormOverlay
                            layoutId={shouldReduceMotion ? undefined : addLayoutId}
                            title={t('apiKey.add')}
                            isPending={createAPIKey.isPending}
                            submitLabel={t('apiKey.form.create')}
                            onSubmit={handleCreate}
                            onClose={() => setIsAdding(false)}
                        />
                    )}
                </AnimatePresence>

                <AnimatePresence>
                    {viewingStats && (
                        <APIKeyStatsCard
                            layoutId={shouldReduceMotion ? undefined : viewingStats.layoutId}
                            apiKey={viewingStats.apiKey}
                            onClose={() => setViewingStats(null)}
                        />
                    )}
                </AnimatePresence>

                <AnimatePresence>
                    {editingKey && (
                        <APIKeyFormOverlay
                            layoutId={shouldReduceMotion ? undefined : editingKey.layoutId}
                            title={tCommon('edit')}
                            apiKey={editingKey.apiKey}
                            isPending={updateAPIKey.isPending}
                            submitLabel={t('apiKey.form.save')}
                            onSubmit={(data) => handleUpdate(editingKey.apiKey, data)}
                            onClose={() => setEditingKey(null)}
                        />
                    )}
                </AnimatePresence>

                <div className="flex-auto space-y-2">
                    {apiKeysLoading ? (
                        <div className="h-full flex items-center justify-center text-sm text-muted-foreground">
                            <Loader2 className="size-4 animate-spin motion-reduce:animate-none" />
                        </div>
                    ) : apiKeysError ? (
                        <div className="h-full flex flex-col items-center justify-center gap-2 text-sm text-destructive">
                            <span>{t('apiKey.loadFailed')}</span>
                            <InlineRetry
                                label={tCommon('listRetry')}
                                onRetry={() => refetchApiKeys()}
                                isRetrying={apiKeysFetching}
                            />
                        </div>
                    ) : apiKeys?.length === 0 ? (
                        <div className="h-full flex items-center justify-center text-sm text-muted-foreground">
                            {t('apiKey.empty')}
                        </div>
                    ) : (
                        <AnimatePresence>
                            {sortedApiKeys.map((apiKey) => {
                                const statsLayoutId = `${statsPrefix}-${apiKey.id}`;
                                const editLayoutId = `${editPrefix}-${apiKey.id}`;
                                const deleteLayoutId = `${deletePrefix}${apiKey.id}`;
                                return (
                                    <APIKeyKeyItem
                                        key={apiKey.id}
                                        apiKey={apiKey}
                                        statsLayoutId={statsLayoutId}
                                        editLayoutId={editLayoutId}
                                        deleteLayoutId={deleteLayoutId}
                                        isViewingStats={viewingStats?.apiKey.id === apiKey.id}
                                        isEditing={editingKey?.apiKey.id === apiKey.id}
                                        onViewStats={() => {
                                            closeAllOverlays();
                                            setViewingStats({ apiKey, layoutId: statsLayoutId });
                                        }}
                                        onEdit={() => {
                                            closeAllOverlays();
                                            setEditingKey({ apiKey, layoutId: editLayoutId });
                                        }}
                                        onDelete={() => handleDelete(apiKey.id)}
                                        isDeleting={deleteAPIKey.isPending && deletingId === apiKey.id}
                                    />
                                );
                            })}
                        </AnimatePresence>
                    )}
                </div>
            </div>
        </div>
    );
}

function APIKeyDialogPanel() {
    const { setIsOpen } = useMorphingDialog();
    const tCommon = useTranslations('common');
    return (
        <APIKeyPanelBase
            idPrefix="apikey-dialog"
            containerClassName="relative flex min-h-0 flex-1 flex-col"
            listClassName="overscroll-contain"
            renderHeaderExtra={() => (
                <button
                    type="button"
                    onClick={() => setIsOpen(false)}
                    className="pressable focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring h-9 w-9 flex items-center justify-center rounded-lg bg-muted/60 text-muted-foreground hover:bg-muted"
                    aria-label={tCommon('close')}
                    title={tCommon('close')}
                >
                    <X className="size-4" />
                </button>
            )}
        />
    );
}

export function SettingAPIKey() {
    const t = useTranslations('setting');

    return (
        <APIKeyPanelBase
            idPrefix="apikey"
            containerClassName="relative overflow-clip rounded-3xl border border-border bg-card"
            listClassName="h-72"
            renderHeaderExtra={() => (
                <MorphingDialog>
                    <MorphingDialogTrigger
                        className="pressable h-9 w-9 flex items-center justify-center rounded-lg bg-muted/60 text-muted-foreground hover:bg-muted"
                        ariaLabel={t('apiKey.expand')}
                    >
                        <Maximize2 className="size-4" />
                    </MorphingDialogTrigger>
                    <MorphingDialogContainer>
                        <MorphingDialogContent className="relative flex max-h-full w-screen max-w-full flex-col rounded-3xl bg-card text-card-foreground md:max-w-xl">
                            <APIKeyDialogPanel />
                        </MorphingDialogContent>
                    </MorphingDialogContainer>
                </MorphingDialog>
            )}
        />
    );
}
