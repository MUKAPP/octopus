import { useTranslations } from 'use-intl';
import { useId } from 'react';
import type { AttemptExtensionDecision, RelayLog } from '@/api/endpoints/log';
import { useExtensionBindings, useExtensionList, useRequestExtensionAudits } from '@/api/extensions';
import { Badge } from '@/components/ui/badge';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Switch } from '@/components/ui/switch';
import { Button } from '@/components/ui/button';
import { extensionRegistry } from './registry';
import { useExtensionRevision } from './use-revision';
import { invalidConfigField } from './declarative-config';
import {
    Select,
    SelectContent,
    SelectItem,
    SelectTrigger,
    SelectValue,
} from '@/components/ui/select';


interface SchemaProperty {
    type?: string;
    min?: number;
    minimum?: number;
    max?: number;
    maximum?: number;
    enum?: unknown[];
    description?: string;
}

/** L1 声明式配置表单：根据 configSchema 自动生成校验控件。 */
export function DeclarativeConfigForm({
    schema,
    value,
    onChange,
    fieldLabels,
    sources,
    onInherit,
}: {
    schema?: Record<string, unknown>;
    value: Record<string, unknown>;
    onChange: (next: Record<string, unknown>) => void;
    fieldLabels?: Record<string, string>;
    sources?: Record<string, 'default' | 'instance' | 'binding'>;
    onInherit?: (key: string) => void;
}) {
    const id = useId();
    const t = useTranslations('extensions');
    const props = (schema?.properties ?? {}) as Record<string, SchemaProperty>;
    const keys = Object.keys(props);
    const invalid = invalidConfigField(schema, value);
    if (keys.length === 0) return null;

    return (
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            {keys.map((key) => {
                const rule = props[key] ?? {};
                const label = fieldLabels?.[key] ?? key;
                const current = value[key];
                const caption = <span className="inline-flex flex-wrap items-center gap-1">{label}
                    {sources?.[key] && <span className="font-normal text-muted-foreground">({t(`configSource.${sources[key]}`)})</span>}
                    {onInherit && sources?.[key] === 'binding' && <Button type="button" size="sm" variant="ghost" className="h-5 px-1 text-[10px]" onClick={() => onInherit(key)}>{t('declarative.inherit')}</Button>}
                </span>;

                if (rule.type === 'boolean') {
                    return (
                        <div key={key} className="flex items-center justify-between rounded-xl border border-border px-3 py-2">
                            <Label htmlFor={`${id}-${key}`} className="text-xs font-medium">
                                {caption}
                            </Label>
                            <Switch
                                id={`${id}-${key}`}
                                checked={Boolean(current)}
                                onCheckedChange={(checked) => onChange({ ...value, [key]: checked })}
                            />
                        </div>
                    );
                }

                if (Array.isArray(rule.enum) && rule.enum.length > 0) {
                    const currentIndex = rule.enum.findIndex((option) => Object.is(option, current));
                    const strVal = currentIndex < 0 ? '' : String(currentIndex);
                    return (
                        <div key={key} className="space-y-1">
                            <Label htmlFor={`${id}-${key}`} className="text-xs font-medium">
                                {caption}
                            </Label>
                            <Select
                                value={strVal}
                                onValueChange={(next) => {
                                    const option = rule.enum?.[Number(next)];
                                    if (option !== undefined) onChange({ ...value, [key]: option });
                                }}
                            >
                                <SelectTrigger id={`${id}-${key}`} className="h-9 rounded-xl">
                                    <SelectValue />
                                </SelectTrigger>
                                <SelectContent>
                                    {rule.enum.map((opt, index) => (
                                        <SelectItem key={`${index}-${String(opt)}`} value={String(index)}>
                                            {String(opt)}
                                        </SelectItem>
                                    ))}
                                </SelectContent>
                            </Select>
                        </div>
                    );
                }

                if (rule.type === 'integer' || rule.type === 'number') {
                    const min = rule.min ?? rule.minimum;
                    const max = rule.max ?? rule.maximum;
                    return (
                        <div key={key} className="space-y-1">
                            <Label htmlFor={`${id}-${key}`} className="text-xs font-medium">
                                {caption}
                            </Label>
                            <Input
                                id={`${id}-${key}`}
                                ref={(node) => node?.setCustomValidity(invalid ? t('installed.invalidConfigField', { field: invalid }) : '')}
                                type="number"
                                min={min}
                                max={max}
                                step={rule.type === 'integer' ? 1 : 'any'}
                                value={current == null ? '' : String(current)}
                                onChange={(e) => {
                                    const raw = e.target.value;
                                    if (raw === '') {
                                        const copy = { ...value };
                                        delete copy[key];
                                        onChange(copy);
                                        return;
                                    }
                                    const parsed = Number(raw);
                                    if (!Number.isNaN(parsed)) {
                                        onChange({ ...value, [key]: parsed });
                                    }
                                }}
                                className="h-9 rounded-xl"
                            />
                        </div>
                    );
                }

                return (
                    <div key={key} className="space-y-1">
                        <Label htmlFor={`${id}-${key}`} className="text-xs font-medium">
                            {caption}
                        </Label>
                        <Input
                            id={`${id}-${key}`}
                            value={current == null ? '' : String(current)}
                            onChange={(e) => onChange({ ...value, [key]: e.target.value })}
                            className="h-9 rounded-xl"
                        />
                    </div>
                );
            })}
        </div>
    );
}

/** 展示全局或明确关联当前渠道的绑定；其他维度仍需在实际请求中匹配。 */
export function ChannelExtensionBindingsSection({ channelId }: { channelId: number }) {
    const t = useTranslations('extensions');
    const { data: bindings } = useExtensionBindings();
    const { data: extensions } = useExtensionList();
    const matched = (bindings ?? []).filter((b) => {
        if (!b.enabled) return false;
        let channelIds: number[] = [];
        if (b.match_json) {
            try {
                const match = JSON.parse(b.match_json);
                channelIds = match?.channel_ids ?? [];
                if (!Array.isArray(channelIds)) return false;
            } catch {
                return false;
            }
        }
        // parseBindingMatch 将 channel 的 scope_id 追加到 channel_ids，而非覆盖原过滤条件。
        if (b.scope_type === 'channel' && Number(b.scope_id) === channelId) return true;
        return channelIds.length > 0 ? channelIds.includes(channelId) : b.scope_type === 'global';
    });

    if (matched.length === 0) return null;
    return (
        <div className="space-y-2 rounded-2xl border border-border/80 bg-muted/30 p-3">
            <div className="text-xs font-semibold text-foreground">{t('channelBindingsTitle')}</div>
            <div className="space-y-1.5">
                {matched.map((b) => {
                    const instance = extensions?.items.find((item) => item.extension.id === b.extension_id)?.extension;
                    let defaults: Record<string, unknown> = {}, config: Record<string, unknown> = {}, override: Record<string, unknown> = {};
                    try {
                        defaults = JSON.parse(instance?.manifest_json || '{}').config ?? {};
                        config = JSON.parse(instance?.config_json || '{}');
                        override = JSON.parse(b.config_override_json || '{}');
                    } catch { /* 无法解析的既有记录只展示绑定状态。 */ }
                    const effective = { ...defaults, ...config, ...override };
                    return (
                    <div key={b.id} className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-border/60 bg-background/80 px-2.5 py-1.5 text-xs">
                        <span className="font-mono font-medium">{b.extension_id}</span>
                        <div className="flex flex-wrap items-center gap-1">
                            <Badge variant="outline" className="text-[10px]">
                                {t.has(`bindings.modes.${b.mode}`) ? t(`bindings.modes.${b.mode}`) : b.mode}
                            </Badge>
                            {b.required && (
                                <Badge variant="secondary" className="text-[10px]">
                                    {t('bindings.required')}
                                </Badge>
                            )}
                            <Badge variant="outline" className="text-[10px]">
                                {t.has(`bindings.onMismatches.${b.on_mismatch}`) ? t(`bindings.onMismatches.${b.on_mismatch}`) : b.on_mismatch}
                            </Badge>
                        </div>
                        {Object.keys(effective).length > 0 && <details className="w-full"><summary className="action-row cursor-pointer text-muted-foreground">{t('declarative.effectiveConfig')}</summary>
                            <dl className="mt-1 space-y-1">{Object.entries(effective).map(([key, value]) => <div key={key} className="flex flex-wrap justify-between gap-2">
                                <dt>{key} <span className="text-muted-foreground">({t(`configSource.${Object.hasOwn(override, key) ? 'binding' : Object.hasOwn(config, key) ? 'instance' : 'default'}`)})</span></dt>
                                <dd className="font-mono">{JSON.stringify(value)}</dd>
                            </div>)}</dl>
                        </details>}
                    </div>
                ); })}
            </div>
        </div>
    );
}

/** 日志尝试详情中渲染结构化扩展决策（仅标量字段，不含正文与密钥）。 */
export function LogAttemptExtensionDecisionView({ decision, declared = false }: { decision: AttemptExtensionDecision; declared?: boolean }) {
    'use no memo';
    useExtensionRevision();
    const t = useTranslations('extensions');
    if (!declared && extensionRegistry.getSlotItems('log.attempt.detail').some((item) => item.extensionId === decision.extension_id && item.id.startsWith('declarative:log_panels:'))) return null;
    const entries = decision.fields ? Object.entries(decision.fields) : [];
    const actionLabel = t.has(`decisionActions.${decision.action}`) ? t(`decisionActions.${decision.action}`) : decision.action;
    const reasonLabel = decision.reason
        ? (t.has(`reasons.${decision.reason}`) ? t(`reasons.${decision.reason}`) : decision.reason)
        : undefined;
    const modeLabel = decision.mode
        ? (t.has(`bindings.modes.${decision.mode}`) ? t(`bindings.modes.${decision.mode}`) : decision.mode)
        : undefined;

    return (
        <div className="mt-2 space-y-1.5 rounded-xl border border-border/70 bg-muted/40 p-2.5 text-xs">
            <div className="flex flex-wrap items-center gap-1.5">
                <span className="font-semibold text-foreground">{t('logDecisionTitle')}</span>
                <Badge variant="secondary" className="font-mono text-[10px]">
                    {decision.extension_id}
                    {decision.extension_version ? `@${decision.extension_version}` : ''}
                </Badge>
                {decision.binding_id !== undefined && decision.binding_id > 0 && (
                    <Badge variant="outline" className="font-mono text-[10px]">
                        {t('bindingRef', { id: decision.binding_id })}
                    </Badge>
                )}
                {modeLabel && (
                    <Badge variant="outline" className="text-[10px]" title={decision.mode}>
                        {modeLabel}
                    </Badge>
                )}
                <Badge variant="outline" className="text-[10px]" title={decision.action}>
                    {actionLabel}
                </Badge>
                {reasonLabel && (
                    <Badge variant="outline" className="text-[10px]" title={decision.reason}>
                        {reasonLabel}
                    </Badge>
                )}
                {decision.hook && (
                    <span className="text-[10px] text-muted-foreground">{decision.hook}</span>
                )}
                {decision.algorithm_version && (
                    <span className="text-[10px] text-muted-foreground">({decision.algorithm_version})</span>
                )}
            </div>
            {entries.length > 0 && (
                <div className="flex flex-wrap gap-x-3 gap-y-1 text-[11px] text-muted-foreground">
                    {entries.map(([k, v]) => {
                        const fieldLabel = t.has(`fields.${k}`) ? t(`fields.${k}`) : k;
                        return (
                            <span key={k} title={k}>
                                {fieldLabel}=<span className="font-mono text-foreground">{String(v)}</span>
                            </span>
                        );
                    })}
                </div>
            )}
        </div>
    );
}

function parseAuditFields(raw?: string): Array<[string, unknown]> {
    if (!raw) return [];
    try {
        const parsed = JSON.parse(raw) as unknown;
        if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
            return Object.entries(parsed as Record<string, unknown>);
        }
    } catch {
        // 忽略无效 JSON
    }
    return [];
}

/** 请求级扩展决策与声明式策略审计汇总视图（挂载于 log.request.detail 区域）。 */
export function LogRequestExtensionDecisionView({ log }: { log: RelayLog }) {
    const t = useTranslations('extensions');
    const auditsQuery = useRequestExtensionAudits(log.id, log.id > 0);
    const audits = auditsQuery.data ?? [];
    if (audits.length === 0) return null;

    return (
        <section className="space-y-2 rounded-2xl border border-border/80 bg-muted/30 p-3 text-xs">
            <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="font-semibold text-foreground">{t('logRequestDecisionsTitle')}</span>
                <Badge variant="secondary" className="text-[10px]">
                    {audits.length}
                </Badge>
            </div>
            <div className="space-y-1.5">
                {audits.map((a) => {
                    const fields = parseAuditFields(a.fields_json);
                    const decisionLabel = t.has(`decisionActions.${a.decision}`) ? t(`decisionActions.${a.decision}`) : a.decision;
                    const reasonLabel = a.reason
                        ? (t.has(`reasons.${a.reason}`) ? t(`reasons.${a.reason}`) : a.reason)
                        : undefined;
                    const modeLabel = a.mode
                        ? (t.has(`bindings.modes.${a.mode}`) ? t(`bindings.modes.${a.mode}`) : a.mode)
                        : undefined;
                    return (
                        <div key={a.id} className="space-y-1 rounded-xl border border-border/60 bg-background/80 p-2">
                            <div className="flex flex-wrap items-center gap-1.5">
                                <Badge variant="secondary" className="font-mono text-[10px]">
                                    {a.extension_id}
                                    {a.extension_version ? `@${a.extension_version}` : ''}
                                </Badge>
                                <span className="font-mono text-[10px] text-muted-foreground">{a.hook}</span>
                                {a.binding_id > 0 && (
                                    <Badge variant="outline" className="font-mono text-[10px]">
                                        {t('bindingRef', { id: a.binding_id })}
                                    </Badge>
                                )}
                                {modeLabel && (
                                    <Badge variant="outline" className="text-[10px]" title={a.mode}>
                                        {modeLabel}
                                    </Badge>
                                )}
                                <Badge variant="outline" className="text-[10px]" title={a.decision}>
                                    {decisionLabel}
                                </Badge>
                                {reasonLabel && (
                                    <Badge variant="outline" className="text-[10px]" title={a.reason}>
                                        {reasonLabel}
                                    </Badge>
                                )}
                                {a.error_code && (
                                    <Badge variant="destructive" className="font-mono text-[10px]">
                                        {a.error_code}
                                    </Badge>
                                )}
                                {a.original_model && (
                                    <span className="font-mono text-[10px] text-muted-foreground">
                                        {t('audits.originalModel')}: {a.original_model}
                                    </span>
                                )}
                                <span className="ml-auto font-mono text-[10px] text-muted-foreground">
                                    {a.duration_ms}ms
                                </span>
                            </div>
                            {fields.length > 0 && (
                                <div className="flex flex-wrap gap-x-3 gap-y-1 text-[11px] text-muted-foreground">
                                    {fields.map(([k, v]) => {
                                        const fieldLabel = t.has(`fields.${k}`) ? t(`fields.${k}`) : k;
                                        return (
                                            <span key={k} title={k}>
                                                {fieldLabel}=<span className="font-mono text-foreground">{String(v)}</span>
                                            </span>
                                        );
                                    })}
                                </div>
                            )}
                        </div>
                    );
                })}
            </div>
        </section>
    );
}
