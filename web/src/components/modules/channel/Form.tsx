import { AutoGroupType, ChannelType, type Channel, type ChannelExtensionBindingInput, useFetchModel } from '@/api/channel';
import {
    Select,
    SelectContent,
    SelectItem,
    SelectTrigger,
    SelectValue,
} from '@/components/ui/select';
import { Switch } from '@/components/ui/switch';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Badge } from '@/components/ui/badge';
import { toast } from '@/components/common/Toast';
import { useTranslations } from 'use-intl';
import { useEffect, useRef, useState } from 'react';
import { RefreshCw, X, Plus } from 'lucide-react';
import { ExtensionBoundary, ExtensionSlot } from '@/extensions';

export interface ChannelKeyFormItem {
    id?: number;
    enabled: boolean;
    channel_key: string;
    status_code?: number;
    last_use_time_stamp?: number;
    total_cost?: number;
    remark?: string;
}

export interface ChannelFormData {
    extension_bindings?: ChannelExtensionBindingInput[];
    name: string;
    type: ChannelType;
    base_urls: Channel['base_urls'];
    custom_header: Channel['custom_header'];
    channel_proxy: string;
    param_override: string;
    param_append: string;
    keys: ChannelKeyFormItem[];
    model: string;
    custom_model: string;
    enabled: boolean;
    proxy: boolean;
    auto_sync: boolean;
    rate_multiplier: number;
    priority: number;
    auto_group: AutoGroupType;
    match_regex: string;
}

export interface ChannelFormProps {
    formData: ChannelFormData;
    onFormDataChange: (data: ChannelFormData) => void;
    onSubmit: (event: React.FormEvent<HTMLFormElement>) => void;
    isPending: boolean;
    submitText: string;
    pendingText: string;
    onCancel?: () => void;
    cancelText?: string;
    idPrefix?: string;
    formId?: string;
    hideFooter?: boolean;
    /** 编辑入口允许倍率为 0，默认（创建入口）仍要求大于 0。 */
    allowZeroRateMultiplier?: boolean;
}

import {
    Accordion,
    AccordionContent,
    AccordionItem,
    AccordionTrigger,
} from "@/components/ui/accordion";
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
} from "@/components/ui/alert-dialog";

export function DefaultChannelParamAppend({ value, onChange, idPrefix }: {
    value: string;
    onChange: (value: string) => void;
    idPrefix: string;
}) {
    const t = useTranslations('channel.form');
    return (
        <div className="space-y-2">
            <label htmlFor={`${idPrefix}-param-append`} className="text-sm font-medium text-card-foreground">{t('paramAppend')}</label>
            <textarea id={`${idPrefix}-param-append`} value={value} onChange={(event) => onChange(event.target.value)} placeholder={t('paramAppendPlaceholder')}
                className="scrollbar min-h-28 w-full rounded-xl border border-input bg-transparent dark:bg-background/50 px-3 py-2 text-base sm:text-sm text-foreground shadow-xs outline-hidden transition-[color,box-shadow] motion-reduce:transition-none focus-visible:border-ring focus-visible:ring-ring/50 focus-visible:ring-[3px]" />
        </div>
    );
}

export function ChannelForm({
    formData,
    onFormDataChange,
    onSubmit,
    isPending,
    submitText,
    pendingText,
    onCancel,
    cancelText,
    idPrefix = 'channel',
    formId,
    hideFooter = false,
    allowZeroRateMultiplier = false,
}: ChannelFormProps) {
    const t = useTranslations('channel.form');
    const tCommon = useTranslations('common');

    // Ensure base_urls / keys always keep at least 1 row; custom_header allows 0 rows.
    useEffect(() => {
        if (!formData.base_urls || formData.base_urls.length === 0) {
            onFormDataChange({ ...formData, base_urls: [{ url: '', delay: 0 }] });
            return;
        }
        if (!formData.keys || formData.keys.length === 0) {
            onFormDataChange({ ...formData, keys: [{ enabled: true, channel_key: '' }] });
        }
    }, [formData, onFormDataChange]);

    const autoModels = formData.model
        ? formData.model.split(',').map((m) => m.trim()).filter(Boolean)
        : [];
    const customModels = formData.custom_model
        ? formData.custom_model.split(',').map((m) => m.trim()).filter(Boolean)
        : [];
    const [inputValue, setInputValue] = useState('');
    const inputRef = useRef<HTMLInputElement>(null);
    // 倍率用字符串草稿，避免 type=number + 即时 parse 时无法输入 0.0x
    const [rateMultiplierDraft, setRateMultiplierDraft] = useState(() => String(formData.rate_multiplier));
    const rateMultiplierFocusedRef = useRef(false);
    // 优先级在聚焦期间保留字符串草稿，允许清空重输而不回弹为 0
    const [priorityDraft, setPriorityDraft] = useState<string | null>(null);

    const fetchModel = useFetchModel();

    const effectiveKey =
        formData.keys.find((k) => k.enabled && k.channel_key.trim())?.channel_key.trim() || '';

    const updateModels = (nextAuto: string[], nextCustom: string[]) => {
        const model = nextAuto.join(',');
        const custom_model = nextCustom.join(',');
        if (formData.model === model && formData.custom_model === custom_model) return;
        onFormDataChange({ ...formData, model, custom_model });
    };

    // 外部重置/切换渠道时同步显示；输入聚焦期间保留草稿中间态
    useEffect(() => {
        if (rateMultiplierFocusedRef.current) return;
        setRateMultiplierDraft(String(formData.rate_multiplier));
    }, [formData.rate_multiplier]);

    const isValidRateMultiplierDraft = (raw: string) => /^\d*\.?\d*$/.test(raw);

    const parseRateMultiplier = (raw: string): number | null => {
        if (raw.trim() === '') return null;
        const value = Number.parseFloat(raw);
        if (!Number.isFinite(value) || value < 0) return null;
        if (!allowZeroRateMultiplier && value === 0) return null;
        return value;
    };

    const handleRateMultiplierChange = (raw: string) => {
        if (raw !== '' && !isValidRateMultiplierDraft(raw)) return;
        setRateMultiplierDraft(raw);
        const value = parseRateMultiplier(raw);
        if (value !== null && value !== formData.rate_multiplier) {
            onFormDataChange({ ...formData, rate_multiplier: value });
        }
    };

    const handleRateMultiplierBlur = () => {
        rateMultiplierFocusedRef.current = false;
        const value = parseRateMultiplier(rateMultiplierDraft);
        // 空值回退到当前合法值（编辑态合法的 0 保留为 0），否则回到 1。
        const normalized =
            value ?? (formData.rate_multiplier > 0 || (allowZeroRateMultiplier && formData.rate_multiplier === 0)
                ? formData.rate_multiplier
                : 1);
        setRateMultiplierDraft(String(normalized));
        if (normalized !== formData.rate_multiplier) {
            onFormDataChange({ ...formData, rate_multiplier: normalized });
        }
    };

    const handleRefreshModels = async () => {
        if (!formData.base_urls?.[0]?.url || !effectiveKey) return;
        fetchModel.mutate(
            {
                type: formData.type,
                base_urls: formData.base_urls,
                keys: formData.keys
                    .filter((k) => k.channel_key.trim())
                    .map((k) => ({ enabled: k.enabled, channel_key: k.channel_key.trim() })),
                proxy: formData.proxy,
                channel_proxy: formData.channel_proxy?.trim() || null,
                match_regex: formData.match_regex.trim() || null,
                custom_header: formData.custom_header?.filter((h) => h.header_key.trim()) || [],
            },
            {
                onSuccess: (data) => {
                    if (data && data.length > 0) {
                        const nextAuto = Array.from(new Set([...autoModels, ...data].map((m) => m.trim()).filter(Boolean)));
                        updateModels(nextAuto, customModels);
                        toast.success(t('modelRefreshSuccess'));
                    } else {
                        toast.warning(t('modelRefreshEmpty'));
                    }
                },
                onError: (error) => {
                    const errorMessage = error instanceof Error ? error.message : String(error);
                    toast.error(t('modelRefreshFailed'), { description: errorMessage });
                },
            }
        );
    };

    const handleAddModel = (model: string) => {
        const trimmedModel = model.trim();
        if (trimmedModel && !customModels.includes(trimmedModel) && !autoModels.includes(trimmedModel)) {
            updateModels(autoModels, [...customModels, trimmedModel]);
        }
        setInputValue('');
    };

    const handleRemoveAutoModel = (model: string) => {
        updateModels(autoModels.filter(m => m !== model), customModels);
    };

    const handleRemoveCustomModel = (model: string) => {
        updateModels(autoModels, customModels.filter(m => m !== model));
    };

    const handleInputKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
        if (e.key === 'Enter') {
            e.preventDefault();
            if (inputValue.trim()) handleAddModel(inputValue);
        }
    };

    const handleAddKey = () => {
        onFormDataChange({
            ...formData,
            keys: [...formData.keys, { enabled: true, channel_key: '' }],
        });
    };

    const handleUpdateKey = (idx: number, patch: Partial<ChannelKeyFormItem>) => {
        const next = formData.keys.map((k, i) => (i === idx ? { ...k, ...patch } : k));
        onFormDataChange({ ...formData, keys: next });
    };

    const handleRemoveKey = (idx: number) => {
        const curr = formData.keys ?? [];
        if (curr.length <= 1) return;
        const next = curr.filter((_, i) => i !== idx);
        onFormDataChange({ ...formData, keys: next });
    };

    const handleAddBaseUrl = () => {
        onFormDataChange({
            ...formData,
            base_urls: [...(formData.base_urls ?? []), { url: '', delay: 0 }],
        });
    };

    const handleUpdateBaseUrl = (idx: number, patch: Partial<Channel['base_urls'][number]>) => {
        const next = (formData.base_urls ?? []).map((u, i) => (i === idx ? { ...u, ...patch } : u));
        onFormDataChange({ ...formData, base_urls: next });
    };

    const handleRemoveBaseUrl = (idx: number) => {
        const curr = formData.base_urls ?? [];
        if (curr.length <= 1) return;
        onFormDataChange({ ...formData, base_urls: curr.filter((_, i) => i !== idx) });
    };

    const handleAddHeader = () => {
        onFormDataChange({
            ...formData,
            custom_header: [...(formData.custom_header ?? []), { header_key: '', header_value: '' }],
        });
    };

    const handleUpdateHeader = (idx: number, patch: Partial<Channel['custom_header'][number]>) => {
        const next = (formData.custom_header ?? []).map((h, i) => (i === idx ? { ...h, ...patch } : h));
        onFormDataChange({ ...formData, custom_header: next });
    };

    const handleRemoveHeader = (idx: number) => {
        const curr = formData.custom_header ?? [];
        onFormDataChange({ ...formData, custom_header: curr.filter((_, i) => i !== idx) });
    };

    return (
        <form id={formId} onSubmit={onSubmit} className="space-y-4 px-1">
            <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-4">
                <div className="space-y-2">
                    <label htmlFor={`${idPrefix}-name`} className="text-sm font-medium text-card-foreground">
                        {t('name')}
                    </label>
                    <Input
                        className='rounded-xl'
                        id={`${idPrefix}-name`}
                        type="text"
                        value={formData.name}
                        onChange={(event) => onFormDataChange({ ...formData, name: event.target.value })}
                        required
                    />
                </div>

                <div className="space-y-2">
                    <label htmlFor={`${idPrefix}-type`} className="text-sm font-medium text-card-foreground">
                        {t('type')}
                    </label>
                    <Select
                        value={String(formData.type)}
                        onValueChange={(value) => onFormDataChange({ ...formData, type: value as ChannelType })}
                    >
                        <SelectTrigger id={`${idPrefix}-type`} className="w-full">
                            <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                            <SelectItem value={String(ChannelType.OpenAIChat)}>{t('typeOpenAIChat')}</SelectItem>
                            <SelectItem value={String(ChannelType.OpenAIResponse)}>{t('typeOpenAIResponse')}</SelectItem>
                            <SelectItem value={String(ChannelType.Anthropic)}>{t('typeAnthropic')}</SelectItem>
                            <SelectItem value={String(ChannelType.Gemini)}>{t('typeGemini')}</SelectItem>
                            <SelectItem value={String(ChannelType.Volcengine)}>{t('typeVolcengine')}</SelectItem>
                            <SelectItem value={String(ChannelType.OpenAIEmbedding)}>{t('typeOpenAIEmbedding')}</SelectItem>
                            <SelectItem value={String(ChannelType.AnyRouter)}>{t('typeAnyRouter')}</SelectItem>
                        </SelectContent>
                    </Select>
                </div>

                <div className="space-y-2">
                    <label htmlFor={`${idPrefix}-rate-multiplier`} className="text-sm font-medium text-card-foreground">
                        {t('rateMultiplier')}
                    </label>
                    <Input
                        id={`${idPrefix}-rate-multiplier`}
                        type="text"
                        inputMode="decimal"
                        autoComplete="off"
                        value={rateMultiplierDraft}
                        onFocus={() => {
                            rateMultiplierFocusedRef.current = true;
                        }}
                        onChange={(event) => handleRateMultiplierChange(event.target.value)}
                        onBlur={handleRateMultiplierBlur}
                        className="rounded-xl"
                    />
                </div>

                <div className="space-y-2">
                    <label
                        htmlFor={`${idPrefix}-priority`}
                        className="text-sm font-medium text-card-foreground"
                        title={t('priorityHint')}
                    >
                        {t('priority')}
                    </label>
                    <Input
                        id={`${idPrefix}-priority`}
                        type="text"
                        inputMode="numeric"
                        autoComplete="off"
                        value={priorityDraft ?? String(formData.priority)}
                        onFocus={() => setPriorityDraft(String(formData.priority))}
                        onChange={(event) => {
                            const raw = event.target.value;
                            if (!/^\d*$/.test(raw)) return;
                            setPriorityDraft(raw);
                            if (raw === '') return;
                            const value = Number.parseInt(raw, 10);
                            if (Number.isFinite(value) && value >= 0 && value !== formData.priority) {
                                onFormDataChange({ ...formData, priority: value });
                            }
                        }}
                        onBlur={() => {
                            const parsed = Number.parseInt(priorityDraft ?? '', 10);
                            const normalized = Number.isFinite(parsed) && parsed >= 0 ? parsed : 0;
                            setPriorityDraft(null);
                            if (normalized !== formData.priority) {
                                onFormDataChange({ ...formData, priority: normalized });
                            }
                        }}
                        className="rounded-xl"
                    />
                </div>
            </div>

            <div className="space-y-2">
                <div className="flex items-center justify-between">
                    <label className="text-sm font-medium text-card-foreground">
                        {t('baseUrls')} {formData.base_urls.length > 0 ? `(${formData.base_urls.length})` : ''}
                    </label>
                    <Button
                        type="button"
                        variant="ghost"
                        size="sm"
                        onClick={handleAddBaseUrl}
                        className="h-6 px-2 text-xs text-muted-foreground/70 hover:text-muted-foreground dark:text-muted-foreground dark:hover:text-foreground hover:bg-transparent"
                    >
                        <Plus className="h-3 w-3 mr-1" />
                        {t('add')}
                    </Button>
                </div>
                <div className="space-y-2">
                    {(formData.base_urls ?? []).map((u, idx) => (
                        <div key={`baseurl-${idx}`} className="flex items-center gap-2">
                            <Input
                                id={`${idPrefix}-base-${idx}`}
                                type="url"
                                value={u.url}
                                onChange={(e) => handleUpdateBaseUrl(idx, { url: e.target.value })}
                                placeholder={t('baseUrlUrl')}
                                required={idx === 0}
                                className="rounded-xl flex-1"
                            />
                            <Button
                                type="button"
                                variant="ghost"
                                size="sm"
                                onClick={() => handleRemoveBaseUrl(idx)}
                                disabled={(formData.base_urls ?? []).length <= 1}
                                className="h-8 w-8 p-0 rounded-xl text-muted-foreground hover:text-destructive disabled:opacity-40 hover:bg-transparent motion-reduce:transition-none"
                                title={tCommon('remove')}
                                aria-label={tCommon('remove')}
                            >
                                <X className="h-4 w-4" />
                            </Button>
                        </div>
                    ))}
                </div>
            </div>

            <div className="space-y-2">
                <div className="flex items-center justify-between">
                    <label className="text-sm font-medium text-card-foreground">
                        {t('apiKey')} {formData.keys.length > 0 ? `(${formData.keys.length})` : ''}
                    </label>
                    <Button
                        type="button"
                        variant="ghost"
                        size="sm"
                        onClick={handleAddKey}
                        className="h-6 px-2 text-xs text-muted-foreground/70 hover:text-muted-foreground dark:text-muted-foreground dark:hover:text-foreground hover:bg-transparent"
                    >
                        <Plus className="h-3 w-3 mr-1" />
                        {t('add')}
                    </Button>
                </div>
                <div className="space-y-2">
                    {(formData.keys ?? []).map((k, idx) => (
                        <div key={k.id ?? `new-${idx}`} className="flex flex-wrap items-center gap-2 sm:flex-nowrap">
                            <Input
                                type="text"
                                value={k.channel_key}
                                onChange={(e) => handleUpdateKey(idx, { channel_key: e.target.value })}
                                placeholder={t('apiKey')}
                                required={idx === 0}
                                className="min-w-0 flex-1 basis-full sm:basis-auto"
                            />
                            <Input
                                type="text"
                                value={k.remark ?? ''}
                                onChange={(e) => handleUpdateKey(idx, { remark: e.target.value })}
                                placeholder={t('remark')}
                                className="min-w-0 flex-1 sm:w-32 sm:flex-none"
                            />
                            <Switch
                                checked={k.enabled}
                                onCheckedChange={(checked) => handleUpdateKey(idx, { enabled: checked })}
                                aria-label={k.enabled ? tCommon('enable') : tCommon('disable')}
                            />
                            <Button
                                type="button"
                                variant="ghost"
                                size="sm"
                                onClick={() => handleRemoveKey(idx)}
                                disabled={(formData.keys ?? []).length <= 1}
                                className="h-8 w-8 p-0 rounded-xl text-muted-foreground hover:text-destructive hover:bg-transparent disabled:opacity-40 motion-reduce:transition-none"
                                title={tCommon('remove')}
                                aria-label={tCommon('remove')}
                            >
                                <X className="h-4 w-4" />
                            </Button>
                        </div>
                    ))}
                </div>
            </div>

            <div className="space-y-2">
                <div className="flex items-center justify-between">
                    <label className="text-sm font-medium text-card-foreground">{t('model')}</label>
                    <Button
                        type="button"
                        variant="ghost"
                        size="sm"
                        onClick={handleRefreshModels}
                        disabled={!formData.base_urls?.[0]?.url || !effectiveKey || fetchModel.isPending}
                        className="h-6 px-2 text-xs text-muted-foreground hover:text-foreground hover:bg-transparent"
                    >
                        <RefreshCw className={`h-3 w-3 mr-1 motion-reduce:animate-none ${fetchModel.isPending ? 'animate-spin' : ''}`} />
                        {t('modelRefresh')}
                    </Button>
                </div>

                <div className="relative">
                    <Input
                        ref={inputRef}
                        id={`${idPrefix}-model-custom`}
                        type="text"
                        value={inputValue}
                        onChange={(e) => setInputValue(e.target.value)}
                        onKeyDown={handleInputKeyDown}
                        placeholder={t('modelCustomPlaceholder')}
                        className="pr-10 rounded-xl"
                    />
                    {inputValue.trim() && !customModels.includes(inputValue.trim()) && !autoModels.includes(inputValue.trim()) && (
                        <Button
                            type="button"
                            variant="ghost"
                            size="sm"
                            onClick={() => handleAddModel(inputValue)}
                            className="absolute rounded-lg right-1 top-1/2 -translate-y-1/2 h-7 w-7 p-0 text-muted-foreground hover:bg-accent hover:text-accent-foreground transition-colors motion-reduce:transition-none"
                            title={t('modelAdd')}
                            aria-label={t('modelAdd')}
                        >
                            <Plus className="size-4" />
                        </Button>
                    )}
                </div>

                <div className="space-y-2">
                    <div className="flex items-center justify-between">
                        <label className="text-xs font-medium text-card-foreground">
                            {t('modelSelected')} {(autoModels.length + customModels.length) > 0 && `(${autoModels.length + customModels.length})`}
                        </label>
                        {(autoModels.length + customModels.length) > 0 && (
                            <AlertDialog>
                                <AlertDialogTrigger asChild>
                                    <Button
                                        type="button"
                                        variant="ghost"
                                        size="sm"
                                        className="h-6 px-2 text-xs text-muted-foreground hover:text-foreground hover:bg-transparent"
                                    >
                                        {t('modelClearAll')}
                                    </Button>
                                </AlertDialogTrigger>
                                <AlertDialogContent>
                                    <AlertDialogHeader>
                                        <AlertDialogTitle>{t('modelClearConfirm.title')}</AlertDialogTitle>
                                        <AlertDialogDescription>{t('modelClearConfirm.description')}</AlertDialogDescription>
                                    </AlertDialogHeader>
                                    <AlertDialogFooter>
                                        <AlertDialogCancel>{tCommon('cancel')}</AlertDialogCancel>
                                        <AlertDialogAction variant="destructive" onClick={() => updateModels([], [])}>
                                            {t('modelClearConfirm.confirm')}
                                        </AlertDialogAction>
                                    </AlertDialogFooter>
                                </AlertDialogContent>
                            </AlertDialog>
                        )}
                    </div>
                    <div className="scrollbar rounded-xl border border-border bg-muted/30 p-2.5 max-h-40 min-h-12 overflow-y-auto">
                        {(autoModels.length + customModels.length) > 0 ? (
                            <div className="flex flex-wrap gap-1.5">
                                {autoModels.map((model) => (
                                    <Badge key={model} variant="secondary" className="bg-muted hover:bg-muted/80">
                                        {model}
                                        <button
                                            type="button"
                                            onClick={() => handleRemoveAutoModel(model)}
                                            aria-label={`${tCommon('remove')} ${model}`}
                                            className="ml-1 rounded-sm opacity-70 hover:opacity-100 focus-visible:outline-2 focus-visible:outline-ring"
                                        >
                                            <X className="h-3 w-3" />
                                        </button>
                                    </Badge>
                                ))}
                                {customModels.map((model) => (
                                    <Badge key={model} className="bg-primary hover:bg-primary/90">
                                        {model}
                                        <button
                                            type="button"
                                            onClick={() => handleRemoveCustomModel(model)}
                                            aria-label={`${tCommon('remove')} ${model}`}
                                            className="ml-1 rounded-sm opacity-70 hover:opacity-100 focus-visible:outline-2 focus-visible:outline-ring"
                                        >
                                            <X className="h-3 w-3" />
                                        </button>
                                    </Badge>
                                ))}
                            </div>
                        ) : (
                            <div className="flex items-center justify-center h-8 text-xs text-muted-foreground">
                                {t('modelNoSelected')}
                            </div>
                        )}
                    </div>
                </div>
            </div>

            <Accordion type="single" collapsible className="w-full border rounded-xl bg-card">
                <AccordionItem value="advanced" className="border-none">
                    <AccordionTrigger className="text-sm font-medium text-card-foreground py-3 px-4 hover:no-underline hover:bg-muted/30 rounded-xl transition-colors motion-reduce:transition-none">
                        {t('advanced')}
                    </AccordionTrigger>
                    <AccordionContent className="pt-4 px-4 pb-4 space-y-4 border-t">
                        <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
                            <div className="space-y-2">
                                <label htmlFor={`${idPrefix}-auto-group`} className="text-sm font-medium text-card-foreground">
                                    {t('autoGroup')}
                                </label>
                                <Select
                                    value={String(formData.auto_group)}
                                    onValueChange={(value) => onFormDataChange({ ...formData, auto_group: Number(value) as AutoGroupType })}
                                >
                                    <SelectTrigger id={`${idPrefix}-auto-group`} className="w-full">
                                        <SelectValue />
                                    </SelectTrigger>
                                    <SelectContent>
                                        <SelectItem value={String(AutoGroupType.None)}>{t('autoGroupNone')}</SelectItem>
                                        <SelectItem value={String(AutoGroupType.Fuzzy)}>{t('autoGroupFuzzy')}</SelectItem>
                                        <SelectItem value={String(AutoGroupType.Exact)}>{t('autoGroupExact')}</SelectItem>
                                        <SelectItem value={String(AutoGroupType.Regex)}>{t('autoGroupRegex')}</SelectItem>
                                    </SelectContent>
                                </Select>
                            </div>

                            <div className="space-y-2">
                                <label htmlFor={`${idPrefix}-channel-proxy`} className="text-sm font-medium text-card-foreground">
                                    {t('channelProxy')}
                                </label>
                                <Input
                                    id={`${idPrefix}-channel-proxy`}
                                    type="text"
                                    value={formData.channel_proxy}
                                    onChange={(e) => onFormDataChange({ ...formData, channel_proxy: e.target.value })}
                                    placeholder={t('channelProxyPlaceholder')}
                                    className="rounded-xl"
                                />
                            </div>
                        </div>

                        <div className="space-y-2">
                            <div className="flex items-center justify-between">
                                <label className="text-sm font-medium text-card-foreground">
                                    {t('customHeader')} {formData.custom_header.length > 0 ? `(${formData.custom_header.length})` : ''}
                                </label>
                                <Button
                                    type="button"
                                    variant="ghost"
                                    size="sm"
                                    onClick={handleAddHeader}
                                    className="h-6 px-2 text-xs text-muted-foreground/70 hover:text-muted-foreground dark:text-muted-foreground dark:hover:text-foreground hover:bg-transparent"
                                >
                                    <Plus className="h-3 w-3 mr-1" />
                                    {t('customHeaderAdd')}
                                </Button>
                            </div>
                            {(formData.custom_header ?? []).length > 0 && (
                                <div className="space-y-2">
                                    {(formData.custom_header ?? []).map((h, idx) => (
                                        <div key={`hdr-${idx}`} className="flex items-center gap-2">
                                            <Input
                                                type="text"
                                                value={h.header_key}
                                                onChange={(e) => handleUpdateHeader(idx, { header_key: e.target.value })}
                                                placeholder={t('customHeaderKey')}
                                                className="rounded-xl flex-1"
                                            />
                                            <Input
                                                type="text"
                                                value={h.header_value}
                                                onChange={(e) => handleUpdateHeader(idx, { header_value: e.target.value })}
                                                placeholder={t('customHeaderValue')}
                                                className="rounded-xl flex-1"
                                            />
                                            <Button
                                                type="button"
                                                variant="ghost"
                                                size="sm"
                                                onClick={() => handleRemoveHeader(idx)}
                                                className="h-8 w-8 p-0 rounded-xl text-muted-foreground hover:text-destructive hover:bg-transparent motion-reduce:transition-none"
                                                title={tCommon('remove')}
                                                aria-label={tCommon('remove')}
                                            >
                                                <X className="h-4 w-4" />
                                            </Button>
                                        </div>
                                    ))}
                                </div>
                            )}
                        </div>

                        <div className="space-y-2">
                            <label htmlFor={`${idPrefix}-match-regex`} className="text-sm font-medium text-card-foreground">
                                {t('matchRegex')}
                            </label>
                            <Input
                                id={`${idPrefix}-match-regex`}
                                type="text"
                                value={formData.match_regex}
                                onChange={(e) => onFormDataChange({ ...formData, match_regex: e.target.value })}
                                placeholder={t('matchRegexPlaceholder')}
                                className="rounded-xl"
                            />
                        </div>

                        <div className="space-y-2">
                            <label htmlFor={`${idPrefix}-param-override`} className="text-sm font-medium text-card-foreground">
                                {t('paramOverride')}
                            </label>
                            <textarea
                                id={`${idPrefix}-param-override`}
                                value={formData.param_override}
                                onChange={(e) => onFormDataChange({ ...formData, param_override: e.target.value })}
                                placeholder={t('paramOverridePlaceholder')}
                                className="scrollbar min-h-28 w-full rounded-xl border border-input bg-transparent dark:bg-background/50 px-3 py-2 text-base sm:text-sm text-foreground shadow-xs outline-hidden transition-[color,box-shadow] motion-reduce:transition-none focus-visible:border-ring focus-visible:ring-ring/50 focus-visible:ring-[3px]"
                            />
                        </div>

                        <ExtensionBoundary id="core.channel.paramAppend" instanceId={formId ?? idPrefix} wrapElement defaultComponent={DefaultChannelParamAppend}
                            componentProps={{ value: formData.param_append, onChange: (value: string) => onFormDataChange({ ...formData, param_append: value }), idPrefix }} />
                        <ExtensionSlot id="channel.form.advanced" context={{ formData, onFormDataChange }} />
                    </AccordionContent>
                </AccordionItem>
            </Accordion>

            <ExtensionSlot id="channel.form" context={{ formData, onFormDataChange, idPrefix }} />

            <div className="flex flex-wrap items-center justify-between gap-4 p-4 rounded-xl bg-muted/20 border border-border/50">
                <label className="flex items-center gap-2 cursor-pointer">
                    <Switch
                        checked={formData.enabled}
                        onCheckedChange={(checked) => onFormDataChange({ ...formData, enabled: checked })}
                    />
                    <span className="text-sm font-medium text-card-foreground">{t('enabled')}</span>
                </label>
                <div className="flex items-center gap-6">
                    <label className="flex items-center gap-2 cursor-pointer">
                        <Switch
                            checked={formData.proxy}
                            onCheckedChange={(checked) => onFormDataChange({ ...formData, proxy: checked })}
                        />
                        <span className="text-sm text-card-foreground">{t('proxy')}</span>
                    </label>
                    <label className="flex items-center gap-2 cursor-pointer">
                        <Switch
                            checked={formData.auto_sync}
                            onCheckedChange={(checked) => onFormDataChange({ ...formData, auto_sync: checked })}
                        />
                        <span className="text-sm text-card-foreground">{t('autoSync')}</span>
                    </label>
                </div>
            </div>

            {!hideFooter && (
                <div className="sticky bottom-0 -mx-1 mt-2 flex flex-row gap-2 border-t border-border/60 bg-card px-1 pt-3 pb-1">
                    {onCancel && cancelText && (
                        <Button
                            type="button"
                            variant="secondary"
                            onClick={onCancel}
                            className="flex-1 rounded-xl h-11"
                        >
                            {cancelText}
                        </Button>
                    )}
                    <Button
                        type="submit"
                        disabled={isPending}
                        className="flex-1 rounded-xl h-11"
                    >
                        {isPending ? pendingText : submitText}
                    </Button>
                </div>
            )}
        </form>
    );
}
