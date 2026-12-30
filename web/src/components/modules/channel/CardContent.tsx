import { useId, useMemo, useState } from 'react';
import {
    Trash2,
    CheckCircle2,
    XCircle,
    FileText,
    DollarSign,
    Clock,
    Activity,
    TrendingUp,
    Globe,
    Key
} from 'lucide-react';
import { useUpdateChannel, useDeleteChannel, type Channel, type ChannelExtensionBindingInput, type UpdateChannelRequest } from '@/api/channel';
import { useExtensionBindings, type ExtensionBinding } from '@/api/extensions';
import {
    MorphingDialogTitle,
    MorphingDialogDescription,
    MorphingDialogClose,
} from '@/components/ui/morphing-dialog';
import { useMorphingDialog } from '@/components/ui/morphing-dialog-context';
import { Tabs, TabsContents, TabsContent } from '@/components/animate-ui/primitives/animate/tabs';
import { type StatsMetricsFormatted } from '@/api/stats';
import { useLocale, useTranslations } from 'use-intl';
import { Button } from '@/components/ui/button';
import { ChannelForm, type ChannelFormData } from './Form';
import { cn, formatMoney, formatMoneyParts, formatMoneyText } from '@/lib/utils';
import { Badge } from '@/components/ui/badge';

import { toast } from '@/components/common/Toast';
import { ProgressiveBlurCard } from '@/components/common/ProgressiveBlurCard';
import { ChannelExtensionBindingsSection, ExtensionBoundary } from '@/extensions';

function buildInitialFormData(channel: Channel): ChannelFormData {
    return {
        name: channel.name,
        type: channel.type,
        enabled: channel.enabled,
        base_urls: channel.base_urls?.length ? channel.base_urls : [{ url: '', delay: 0 }],
        custom_header: channel.custom_header ?? [],
        channel_proxy: channel.channel_proxy ?? '',
        param_override: channel.param_override ?? '',
        param_append: channel.param_append ?? '',
        keys: channel.keys.length > 0
            ? channel.keys.map((k) => ({
                id: k.id,
                enabled: k.enabled,
                channel_key: k.channel_key,
                status_code: k.status_code,
                last_use_time_stamp: k.last_use_time_stamp,
                total_cost: k.total_cost,
                remark: k.remark,
            }))
            : [{ enabled: true, channel_key: '', remark: '' }],
        model: channel.model,
        custom_model: channel.custom_model,
        proxy: channel.proxy,
        auto_sync: channel.auto_sync,
        rate_multiplier: channel.rate_multiplier ?? 1,
        priority: channel.priority ?? 0,
        auto_group: channel.auto_group,
        match_regex: channel.match_regex ?? '',
    };
}

function mapBindingsToInputs(bindings: ExtensionBinding[], channelId: number): ChannelExtensionBindingInput[] {
    return bindings
        .filter((b) => b.scope_type === 'channel' && Number(b.scope_id) === channelId)
        .map((b) => ({
            id: b.id,
            binding_revision: b.revision,
            action: 'update' as const,
            extension_id: b.extension_id,
            expected_revision: 0,
            enabled: b.enabled,
            required: b.required,
            mode: b.mode,
            on_mismatch: b.on_mismatch,
            config_override_json: b.config_override_json ?? '',
            quota_json: b.quota_json ?? '',
        }));
}

export function CardContent({ channel, stats }: { channel: Channel; stats: StatsMetricsFormatted }) {
    const locale = useLocale();
    const { setIsOpen } = useMorphingDialog();
    const updateChannel = useUpdateChannel();
    const deleteChannel = useDeleteChannel();
    const { data: allBindings } = useExtensionBindings();
    const initialChannelBindings = useMemo(
        () => mapBindingsToInputs(allBindings ?? [], channel.id),
        [allBindings, channel.id],
    );
    const [isEditing, setIsEditing] = useState(false);
    const [bindingsDirty, setBindingsDirty] = useState(false);
    const [isConfirmingDelete, setIsConfirmingDelete] = useState(false);
    const [hasDeleteError, setHasDeleteError] = useState(false);
    const [formData, setFormData] = useState<ChannelFormData>(() => ({
        ...buildInitialFormData(channel),
        extension_bindings: initialChannelBindings,
    }));
    const editFormId = useId();
    const t = useTranslations('channel.detail');

    const effectiveFormData = useMemo<ChannelFormData>(() => (
        isEditing && !bindingsDirty
            ? { ...formData, extension_bindings: initialChannelBindings }
            : formData
    ), [isEditing, bindingsDirty, formData, initialChannelBindings]);

    const handleFormDataChange = (next: ChannelFormData) => {
        if (next.extension_bindings !== effectiveFormData.extension_bindings) {
            setBindingsDirty(true);
        }
        setFormData(next);
    };

    const currentView = isEditing ? 'editing' : 'viewing';

    const baseUrlsEqual = (a: Channel['base_urls'] | undefined, b: Channel['base_urls'] | undefined) =>
        JSON.stringify(a ?? []) === JSON.stringify(b ?? []);
    const headersEqual = (a: Channel['custom_header'] | undefined, b: Channel['custom_header'] | undefined) =>
        JSON.stringify(a ?? []) === JSON.stringify(b ?? []);

    const handleUpdate = (event: React.FormEvent<HTMLFormElement>) => {
        event.preventDefault();
        const current = effectiveFormData;
        const req: UpdateChannelRequest = { id: channel.id };
        const originalById = new Map(initialChannelBindings.map((b) => [b.id!, b]));
        const changedBindings = (current.extension_bindings ?? [])
            .filter((b) => {
                if (!b.id) return b.action !== 'delete';
                if (b.action === 'delete') return true;
                const orig = originalById.get(b.id);
                if (!orig) return true;
                return (
                    b.enabled !== orig.enabled ||
                    b.required !== orig.required ||
                    b.mode !== orig.mode ||
                    b.on_mismatch !== orig.on_mismatch ||
                    (b.config_override_json ?? '') !== (orig.config_override_json ?? '') ||
                    (b.quota_json ?? '') !== (orig.quota_json ?? '')
                );
            })
            .map((b): ChannelExtensionBindingInput => ({
                ...b,
                action: b.id ? (b.action === 'delete' ? 'delete' : 'update') : 'create',
            }));
        if (changedBindings.length > 0) {
            req.extension_bindings = changedBindings;
        }

        // only send changed fields to avoid accidental clears
        if (current.name !== channel.name) req.name = current.name;
        if (current.type !== channel.type) req.type = current.type;
        if (current.enabled !== channel.enabled) req.enabled = current.enabled;
        if (!baseUrlsEqual(current.base_urls, channel.base_urls)) {
            req.base_urls = (current.base_urls ?? []).filter((u) => u.url.trim()).map((u) => ({
                url: u.url.trim(),
                delay: Number(u.delay || 0),
            }));
        }
        if (current.model !== channel.model) req.model = current.model;
        if (current.custom_model !== channel.custom_model) req.custom_model = current.custom_model;
        if (current.proxy !== channel.proxy) req.proxy = current.proxy;
        if (current.auto_sync !== channel.auto_sync) req.auto_sync = current.auto_sync;
        if (current.rate_multiplier !== channel.rate_multiplier) req.rate_multiplier = current.rate_multiplier;
        if (current.priority !== channel.priority) req.priority = current.priority;
        if (current.auto_group !== channel.auto_group) req.auto_group = current.auto_group;

        if (!headersEqual(current.custom_header, channel.custom_header)) {
            req.custom_header = (current.custom_header ?? [])
                .map((h) => ({ header_key: h.header_key.trim(), header_value: h.header_value }))
                .filter((h) => h.header_key && h.header_value !== '');
        }

        const nextChannelProxy = current.channel_proxy.trim();
        const curChannelProxy = channel.channel_proxy ?? '';
        if (nextChannelProxy !== curChannelProxy) {
            // Empty string means "clear" for patch semantics; backend maps it to NULL.
            req.channel_proxy = nextChannelProxy;
        }

        const nextParamOverride = current.param_override.trim();
        const curParamOverride = channel.param_override ?? '';
        if (nextParamOverride !== curParamOverride) {
            // Empty string means "clear" for patch semantics; backend maps it to NULL.
            req.param_override = nextParamOverride;
        }

        const nextParamAppend = current.param_append.trim();
        const curParamAppend = channel.param_append ?? '';
        if (nextParamAppend !== curParamAppend) {
            // Empty string means "clear" for patch semantics; backend maps it to NULL.
            req.param_append = nextParamAppend;
        }

        const nextMatchRegex = current.match_regex.trim();
        const curMatchRegex = channel.match_regex ?? '';
        if (nextMatchRegex !== curMatchRegex) {
            // Empty string means "clear" for patch semantics; backend maps it to NULL.
            req.match_regex = nextMatchRegex;
        }

        const originalKeys = channel.keys;
        const originalByID = new Map(originalKeys.map((k) => [k.id, k]));
        const nextKeys = current.keys ?? [];

        const nextIDs = new Set(nextKeys.filter((k) => typeof k.id === 'number').map((k) => k.id as number));
        const keys_to_delete = originalKeys.filter((k) => !nextIDs.has(k.id)).map((k) => k.id);

        const keys_to_add = nextKeys
            .filter((k) => !k.id && k.channel_key.trim())
            .map((k) => ({ enabled: k.enabled, channel_key: k.channel_key, remark: k.remark ?? '' }));

        const keys_to_update = nextKeys
            .filter((k) => typeof k.id === 'number' && originalByID.has(k.id as number))
            .map((k) => {
                const orig = originalByID.get(k.id as number)!;
                const u: { id: number; enabled?: boolean; channel_key?: string; remark?: string } = { id: k.id as number };
                if (k.enabled !== orig.enabled) u.enabled = k.enabled;
                if (k.channel_key !== orig.channel_key) u.channel_key = k.channel_key;
                if ((k.remark ?? '') !== orig.remark) u.remark = k.remark ?? '';
                return Object.keys(u).length > 1 ? u : null;
            })
            .filter((u) => u !== null) as Array<{ id: number; enabled?: boolean; channel_key?: string; remark?: string }>;

        if (keys_to_add.length > 0) req.keys_to_add = keys_to_add;
        if (keys_to_update.length > 0) req.keys_to_update = keys_to_update;
        if (keys_to_delete.length > 0) req.keys_to_delete = keys_to_delete;

        updateChannel.mutate(req, {
            onSuccess: () => {
                setBindingsDirty(false);
                setIsEditing(false);
                setIsOpen(false);
            },
            onError: (error) => {
                const description = error instanceof Error ? error.message : String(error);
                toast.error(t('toast.updateFailed'), { description });
            }
        });
    };

    const handleDeleteClick = () => {
        if (!isConfirmingDelete) {
            setIsConfirmingDelete(true);
            setHasDeleteError(false);
            return;
        }

        deleteChannel.mutate(channel.id, {
            onSuccess: () => {
                setIsOpen(false);
            },
            onError: (error) => {
                setHasDeleteError(true);
                const description = error instanceof Error ? error.message : String(error);
                toast.error(t('toast.deleteFailed'), { description });
            }
        });
    };

    return (
        <>
            <div className="scrollbar -mx-4 -mt-5 min-h-0 flex-1 scroll-pt-19 overflow-y-auto overscroll-contain px-4 pb-3 sm:-mx-6 sm:px-6">
                <MorphingDialogTitle className="sticky top-0 z-10 -mx-4 mb-5 px-4 pt-5 sm:-mx-6 sm:px-6">
                    <ProgressiveBlurCard />
                    <header className="flex items-center justify-between">
                        <h2 className="text-2xl font-bold text-card-foreground">
                            {isEditing ? t('title.edit') : t('title.view')}
                        </h2>
                        <MorphingDialogClose
                            className="relative top-0 right-0"
                            variants={{
                                initial: { opacity: 0, scale: 0.8 },
                                animate: { opacity: 1, scale: 1 },
                                exit: { opacity: 0, scale: 0.8 }
                            }}
                        />
                    </header>
                </MorphingDialogTitle>

                <MorphingDialogDescription disableLayoutAnimation>
                    <Tabs value={currentView}>
                        <TabsContents>
                            <TabsContent value="viewing" >
                                <div className="space-y-4 sm:space-y-5">
                                    <dl className="grid gap-3 grid-cols-1 sm:grid-cols-3">
                                        <div className="rounded-2xl border bg-chart-1/10 p-3 sm:p-4">
                                            <dt className="flex items-center gap-2 mb-2 text-xs font-medium text-muted-foreground">
                                                <Activity className="size-4 text-chart-1" />
                                                {t('metrics.totalRequests')}
                                            </dt>
                                            <dd className="text-xl sm:text-2xl font-bold text-chart-1">
                                                {stats.request_count.formatted.value}
                                                <span className="text-xs font-normal ml-1 text-muted-foreground">{stats.request_count.formatted.unit}</span>
                                            </dd>
                                        </div>

                                        <div className="rounded-2xl border bg-chart-3/10 p-3 sm:p-4">
                                            <dt className="flex items-center gap-2 mb-2 text-xs font-medium text-muted-foreground">
                                                <FileText className="size-4 text-chart-3" />
                                                {t('metrics.totalToken')}
                                            </dt>
                                            <dd className="text-xl sm:text-2xl font-bold text-chart-3">
                                                {stats.total_token.formatted.value}
                                                <span className="text-xs font-normal ml-1 text-muted-foreground">{stats.total_token.formatted.unit}</span>
                                            </dd>
                                        </div>

                                        <div className="rounded-2xl border bg-chart-5/10 p-3 sm:p-4">
                                            <dt className="flex items-center gap-2 mb-2 text-xs font-medium text-muted-foreground">
                                                <DollarSign className="size-4 text-chart-5" />
                                                {t('metrics.totalCost')}
                                            </dt>
                                            <dd className="text-xl sm:text-2xl font-bold tabular-nums text-chart-5">
                                                {(() => {
                                                    const parts = formatMoneyParts(stats.total_cost);
                                                    return (
                                                        <>
                                                            {parts.prefix && <span className="mr-0.5 text-xs font-normal text-muted-foreground">{parts.prefix}</span>}
                                                            {parts.value}
                                                            {parts.suffix && <span className="ml-0.5 text-xs font-normal text-muted-foreground">{parts.suffix}</span>}
                                                        </>
                                                    );
                                                })()}
                                            </dd>
                                        </div>
                                    </dl>

                                    {/* 请求详情 */}
                                    <section className="space-y-3">
                                        <h4 className="flex items-center gap-2 text-xs font-semibold text-muted-foreground uppercase tracking-wider">
                                            <TrendingUp className="size-3.5" />
                                            {t('sections.requests')}
                                        </h4>
                                        <dl className="grid gap-3 grid-cols-1 sm:grid-cols-2">
                                            <div className="rounded-2xl border bg-card p-3 sm:p-4">
                                                <dt className="flex items-center gap-2 mb-2 text-xs text-muted-foreground">
                                                    <CheckCircle2 className="size-4 text-emerald-600 dark:text-emerald-400" />
                                                    {t('metrics.successRequests')}
                                                </dt>
                                                <dd className="text-2xl font-bold text-emerald-600 dark:text-emerald-400">
                                                    {stats.request_success.formatted.value}
                                                    <span className="text-sm font-normal ml-1 text-muted-foreground">{stats.request_success.formatted.unit}</span>
                                                </dd>
                                            </div>

                                            <div className="rounded-2xl border bg-card p-3 sm:p-4">
                                                <dt className="flex items-center gap-2 mb-2 text-xs text-muted-foreground">
                                                    <XCircle className="size-4 text-destructive" />
                                                    {t('metrics.failedRequests')}
                                                </dt>
                                                <dd className="text-2xl font-bold text-destructive">
                                                    {stats.request_failed.formatted.value}
                                                    <span className="text-sm font-normal ml-1 text-muted-foreground">{stats.request_failed.formatted.unit}</span>
                                                </dd>
                                            </div>
                                        </dl>
                                    </section>

                                    {/* Token 使用 */}
                                    <section className="space-y-3">
                                        <h4 className="flex items-center gap-2 text-xs font-semibold text-muted-foreground uppercase tracking-wider">
                                            <FileText className="size-3.5" />
                                            {t('sections.tokens')}
                                        </h4>
                                        <dl className="grid gap-3 grid-cols-1 sm:grid-cols-2">
                                            <div className="rounded-2xl border bg-card p-3 sm:p-4">
                                                <dt className="flex items-center gap-2 mb-2 text-xs text-muted-foreground">
                                                    <div className="size-2 rounded-full bg-chart-1" />
                                                    {t('metrics.inputToken')}
                                                </dt>
                                                <dd className="text-2xl font-bold text-card-foreground">
                                                    {stats.input_token.formatted.value}
                                                    <span className="text-sm font-normal ml-1 text-muted-foreground">{stats.input_token.formatted.unit}</span>
                                                </dd>
                                            </div>

                                            <div className="rounded-2xl border bg-card p-3 sm:p-4">
                                                <dt className="flex items-center gap-2 mb-2 text-xs text-muted-foreground">
                                                    <div className="size-2 rounded-full bg-chart-3" />
                                                    {t('metrics.outputToken')}
                                                </dt>
                                                <dd className="text-2xl font-bold text-card-foreground">
                                                    {stats.output_token.formatted.value}
                                                    <span className="text-sm font-normal ml-1 text-muted-foreground">{stats.output_token.formatted.unit}</span>
                                                </dd>
                                            </div>
                                        </dl>
                                    </section>

                                    {/* 成本详情 */}
                                    <section className="space-y-3">
                                        <h4 className="flex items-center gap-2 text-xs font-semibold text-muted-foreground uppercase tracking-wider">
                                            <DollarSign className="size-3.5" />
                                            {t('sections.costs')}
                                        </h4>
                                        <dl className="grid gap-3 grid-cols-1 sm:grid-cols-2">
                                            <div className="rounded-2xl border bg-card p-3 sm:p-4">
                                                <dt className="flex items-center gap-2 mb-2 text-xs text-muted-foreground">
                                                    <div className="size-2 rounded-full bg-chart-2" />
                                                    {t('metrics.inputCost')}
                                                </dt>
                                                <dd className="text-2xl font-bold tabular-nums text-card-foreground">
                                                    {(() => {
                                                        const parts = formatMoneyParts(stats.input_cost);
                                                        return (
                                                            <>
                                                                {parts.prefix && <span className="mr-0.5 text-sm font-normal text-muted-foreground">{parts.prefix}</span>}
                                                                {parts.value}
                                                                {parts.suffix && <span className="ml-0.5 text-sm font-normal text-muted-foreground">{parts.suffix}</span>}
                                                            </>
                                                        );
                                                    })()}
                                                </dd>
                                            </div>

                                            <div className="rounded-2xl border bg-card p-3 sm:p-4">
                                                <dt className="flex items-center gap-2 mb-2 text-xs text-muted-foreground">
                                                    <div className="size-2 rounded-full bg-chart-5" />
                                                    {t('metrics.outputCost')}
                                                </dt>
                                                <dd className="text-2xl font-bold tabular-nums text-card-foreground">
                                                    {(() => {
                                                        const parts = formatMoneyParts(stats.output_cost);
                                                        return (
                                                            <>
                                                                {parts.prefix && <span className="mr-0.5 text-sm font-normal text-muted-foreground">{parts.prefix}</span>}
                                                                {parts.value}
                                                                {parts.suffix && <span className="ml-0.5 text-sm font-normal text-muted-foreground">{parts.suffix}</span>}
                                                            </>
                                                        );
                                                    })()}
                                                </dd>
                                            </div>
                                        </dl>
                                    </section>

                                    {/* Base URLs */}
                                    <section className="space-y-3">
                                        <h4 className="flex items-center gap-2 text-xs font-semibold text-muted-foreground uppercase tracking-wider">
                                            <Globe className="size-3.5" />
                                            {t('sections.baseUrls')}
                                        </h4>
                                        <div className="rounded-2xl border bg-card overflow-hidden">
                                            {channel.base_urls?.map((url, i) => (
                                                <div key={i} className="flex items-center justify-between p-3 sm:p-4 border-b last:border-0">
                                                    <div className="flex flex-col gap-1 min-w-0">
                                                        <span className="font-mono text-sm truncate select-all">{url.url}</span>
                                                    </div>
                                                    <Badge
                                                        variant="secondary"
                                                        className={cn(
                                                            "h-5 px-1.5 text-xs",
                                                            url.delay < 300
                                                                ? "bg-emerald-500/15 text-emerald-700 dark:text-emerald-400"
                                                                : url.delay < 1000
                                                                    ? "bg-amber-500/15 text-amber-700 dark:text-amber-400"
                                                                    : "bg-destructive/15 text-destructive"
                                                        )}
                                                    >
                                                        {url.delay}ms
                                                    </Badge>
                                                </div>
                                            ))}
                                            {(!channel.base_urls || channel.base_urls.length === 0) && (
                                                <div className="p-4 text-sm text-muted-foreground text-center">{t('noBaseUrls')}</div>
                                            )}
                                        </div>
                                    </section>

                                    {/* Keys */}
                                    <section className="space-y-3">
                                        <h4 className="flex items-center gap-2 text-xs font-semibold text-muted-foreground uppercase tracking-wider">
                                            <Key className="size-3.5" />
                                            {t('sections.keys')}
                                        </h4>
                                        <div className="rounded-2xl border bg-card overflow-hidden">
                                            {channel.keys?.map((key) => (
                                                <div key={key.id} className="flex items-center gap-3 p-3 sm:p-4 border-b last:border-0">
                                                    <div className={cn("size-2 shrink-0 rounded-full", key.enabled ? "bg-emerald-500" : "bg-destructive")} />

                                                    <span className="font-mono text-sm truncate min-w-0 flex-1">
                                                        {key.channel_key.length > 10
                                                            ? `${key.channel_key.slice(0, 4)}...${key.channel_key.slice(-4)}`
                                                            : key.channel_key}
                                                    </span>

                                                    {key.remark && (
                                                        <span className="text-xs text-muted-foreground truncate max-w-24" title={key.remark}>
                                                            {key.remark}
                                                        </span>
                                                    )}

                                                    <div className="flex items-center gap-2 shrink-0">
                                                        {key.last_use_time_stamp > 0 && (
                                                            <span className="text-xs text-muted-foreground whitespace-nowrap hidden sm:inline-block">
                                                                {new Date(key.last_use_time_stamp * 1000).toLocaleString(locale)}
                                                            </span>
                                                        )}

                                                        {key.status_code !== 0 && (
                                                            <Badge
                                                                variant="secondary"
                                                                className={cn(
                                                                    "h-5 px-1.5 text-[10px]",
                                                                    key.status_code === 200
                                                                        ? "bg-emerald-500/15 text-emerald-700 dark:text-emerald-400"
                                                                        : key.status_code === 401 ||
                                                                            key.status_code === 403 ||
                                                                            key.status_code === 429 ||
                                                                            key.status_code >= 500
                                                                            ? "bg-destructive/15 text-destructive"
                                                                            : "bg-amber-500/15 text-amber-700 dark:text-amber-400"
                                                                )}
                                                            >
                                                                {key.status_code}
                                                            </Badge>
                                                        )}

                                                        <Badge variant="secondary" className="h-5 px-1.5 text-[10px] tabular-nums">
                                                            {formatMoneyText(formatMoney(key.total_cost))}
                                                        </Badge>
                                                    </div>
                                                </div>
                                            ))}
                                            {(!channel.keys || channel.keys.length === 0) && (
                                                <div className="p-4 text-sm text-muted-foreground text-center">{t('noKeys')}</div>
                                            )}
                                        </div>
                                    </section>

                                    {/* 扩展绑定 */}
                                    <ChannelExtensionBindingsSection channelId={channel.id} />

                                    {/* 等待时间 */}
                                    <dl className="rounded-2xl border bg-card p-3 sm:p-4">
                                        <dt className="flex items-center gap-2 mb-2 text-xs text-muted-foreground">
                                            <Clock className="size-4 text-primary" />
                                            {t('metrics.avgWaitTime')}
                                        </dt>
                                        <dd className="text-2xl font-bold text-primary">
                                            {stats.wait_time.formatted.value}
                                            <span className="text-sm font-normal ml-1 text-muted-foreground">{stats.wait_time.formatted.unit}</span>
                                        </dd>
                                    </dl>
                                </div>
                            </TabsContent>

                            <TabsContent value="editing">
                                <div className="space-y-4">
                                    <ExtensionBoundary
                                        id="core.channel.edit.form"
                                        instanceId={String(channel.id)}
                                        wrapElement
                                        defaultComponent={ChannelForm}
                                        componentProps={{
                                            formId: editFormId,
                                            hideFooter: true,
                                            formData: effectiveFormData,
                                            onFormDataChange: handleFormDataChange,
                                            onSubmit: handleUpdate,
                                            isPending: updateChannel.isPending,
                                            submitText: t('actions.save'),
                                            pendingText: t('actions.saving'),
                                            onCancel: () => {
                                                setBindingsDirty(false);
                                                setFormData({
                                                    ...buildInitialFormData(channel),
                                                    extension_bindings: initialChannelBindings,
                                                });
                                                setIsEditing(false);
                                            },
                                            cancelText: t('actions.cancel'),
                                            idPrefix: 'channel',
                                            allowZeroRateMultiplier: true,
                                        }}
                                    />
                                    <ChannelExtensionBindingsSection channelId={channel.id} />
                                </div>
                            </TabsContent>
                        </TabsContents>
                    </Tabs>
                </MorphingDialogDescription>
            </div>

            <div className="flex shrink-0 gap-2 border-t border-border/50 pt-4">
                {isEditing ? (
                    <>
                        <Button
                            type="button"
                            variant="secondary"
                            onClick={() => {
                                setBindingsDirty(false);
                                setFormData({
                                    ...buildInitialFormData(channel),
                                    extension_bindings: initialChannelBindings,
                                });
                                setIsEditing(false);
                            }}
                            className="h-11 flex-1 rounded-xl"
                        >
                            {t('actions.cancel')}
                        </Button>
                        <Button
                            type="submit"
                            form={editFormId}
                            disabled={updateChannel.isPending}
                            className="h-11 flex-1 rounded-xl"
                        >
                            {updateChannel.isPending ? t('actions.saving') : t('actions.save')}
                        </Button>
                    </>
                ) : (
                    <>
                        <Button
                            type="button"
                            onClick={() => {
                                if (isConfirmingDelete) {
                                    setIsConfirmingDelete(false);
                                    setHasDeleteError(false);
                                } else {
                                    setBindingsDirty(false);
                                    setFormData({
                                        ...buildInitialFormData(channel),
                                        extension_bindings: initialChannelBindings,
                                    });
                                    setIsConfirmingDelete(false);
                                    setHasDeleteError(false);
                                    setIsEditing(true);
                                }
                            }}
                            variant={isConfirmingDelete ? 'secondary' : 'default'}
                            className="h-11 flex-1 rounded-xl"
                        >
                            {isConfirmingDelete ? t('actions.cancel') : t('actions.edit')}
                        </Button>
                        <Button
                            type="button"
                            onClick={handleDeleteClick}
                            disabled={deleteChannel.isPending}
                            variant="destructive"
                            className="h-11 flex-1 rounded-xl"
                        >
                            <Trash2 className={`size-4 transition-transform motion-reduce:transition-none ${isConfirmingDelete ? 'scale-110 motion-reduce:scale-100' : ''}`} />
                            {deleteChannel.isPending
                                ? t('actions.deleting')
                                : isConfirmingDelete
                                    ? hasDeleteError
                                        ? t('actions.retryDelete')
                                        : t('actions.confirmDelete')
                                    : t('actions.delete')}
                        </Button>
                    </>
                )}
            </div>
        </>
    );
}
