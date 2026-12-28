import { useId, useState } from 'react';
import { useLocale, useTranslations } from 'use-intl';
import { type UIManifestItem, useUpdateExtensionConfig } from '@/api/extensions';
import type { ChannelExtensionBindingInput } from '@/api/channel';
import type { AttemptExtensionDecision } from '@/api/endpoints/log';
import type { ChannelFormData } from '@/components/modules/channel/Form';
import { toast } from '@/components/common/Toast';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Switch } from '@/components/ui/switch';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { DeclarativeConfigForm, LogAttemptExtensionDecisionView } from './declarative';
import { invalidConfigField } from './declarative-config';
import { normalizeExtensionLocaleChain } from './sdk';

function parseOverrideObject(raw?: string): Record<string, unknown> {
    if (!raw) return {};
    try {
        const parsed = JSON.parse(raw) as unknown;
        return parsed && typeof parsed === 'object' && !Array.isArray(parsed)
            ? (parsed as Record<string, unknown>)
            : {};
    } catch {
        return {};
    }
}

function useContributionLabels(item: UIManifestItem, id: string) {
    const locale = useLocale();
    const chain = normalizeExtensionLocaleChain(locale);
    let title = item.name || id;
    const labels: Record<string, string> = {};
    for (const lang of [...chain].reverse()) {
        const messages = item.locales?.[lang];
        if (!messages) continue;
        if (typeof messages[id] === 'string') title = messages[id] as string;
        else if (typeof messages.title === 'string') title = messages.title as string;
        else if (typeof messages.name === 'string') title = messages.name as string;
        const fields = messages.fields ?? messages.config;
        if (fields && typeof fields === 'object' && !Array.isArray(fields)) {
            for (const [key, value] of Object.entries(fields)) {
                if (typeof value === 'string') labels[key] = value;
            }
        }
    }
    return { title, labels };
}

export function DeclarativeSettingsContribution({ item, id }: { item: UIManifestItem; id: string }) {
    const t = useTranslations('extensions');
    const { title, labels } = useContributionLabels(item, id);
    const [config, setConfig] = useState(item.config ?? {});
    const [changed, setChanged] = useState<string[]>([]);
    const mutation = useUpdateExtensionConfig();
    const sources = { ...item.config_sources };
    for (const key of changed) sources[key] = 'instance';
    const save = () => {
        const invalid = invalidConfigField(item.config_schema, config);
        if (invalid) return toast.error(t('installed.invalidConfigField', { field: invalid }));
        mutation.mutate({ id: item.id, config, expected_revision: item.instance_revision }, {
            onSuccess: () => toast.success(t('installed.toast.configSaved')),
            onError: (error) => toast.error(error.message),
        });
    };
    return <section className="space-y-3 rounded-3xl border bg-card p-4">
        <div className="flex items-center justify-between gap-2"><h3 className="text-sm font-semibold">{title}</h3>
            <Button type="button" size="sm" disabled={mutation.isPending} onClick={save}>{t('installed.saveConfig')}</Button></div>
        <p className="font-mono text-xs text-muted-foreground">{item.id}@{item.version}</p>
        <DeclarativeConfigForm schema={item.config_schema} value={config} fieldLabels={labels} sources={sources}
            onChange={(next) => { setChanged([...new Set([...changed, ...Object.keys(next).filter((key) => !Object.is(next[key], config[key]))])]); setConfig(next); }} />
    </section>;
}

export function DeclarativeChannelContribution({ item, id, formData, onFormDataChange }: {
    item: UIManifestItem; id: string; formData: ChannelFormData; onFormDataChange: (data: ChannelFormData) => void;
}) {
    const t = useTranslations('extensions');
    const uid = useId();
    const { title, labels } = useContributionLabels(item, id);
    const drafts = formData.extension_bindings ?? [];
    const draft = drafts.find((entry) => entry.extension_id === item.id);
    const isActive = Boolean(draft && draft.action !== 'delete');
    const setDraft = (next?: ChannelExtensionBindingInput) => onFormDataChange({
        ...formData,
        extension_bindings: [...drafts.filter((entry) => entry.extension_id !== item.id), ...(next ? [next] : [])],
    });
    const override = parseOverrideObject(draft?.config_override_json);
    const config = { ...item.config, ...override };
    const sources: Record<string, 'default' | 'instance' | 'binding'> = { ...item.config_sources };
    for (const key of Object.keys(override)) sources[key] = 'binding';

    const handleToggle = (checked: boolean) => {
        if (checked) {
            if (draft?.id) {
                setDraft({ ...draft, action: 'update', enabled: true });
            } else {
                setDraft({
                    extension_id: item.id,
                    expected_revision: item.instance_revision,
                    action: 'create',
                    enabled: true,
                    required: true,
                    mode: 'enforce',
                    on_mismatch: 'skip_candidate',
                });
            }
            return;
        }
        if (draft?.id) {
            setDraft({ ...draft, action: 'delete' });
        } else {
            setDraft(undefined);
        }
    };

    const updateActiveDraft = (patch: Partial<ChannelExtensionBindingInput>) => {
        if (!draft) return;
        setDraft({
            ...draft,
            ...patch,
            action: draft.id ? 'update' : (draft.action ?? 'create'),
        });
    };

    return (
        <section className="space-y-3 rounded-xl border bg-muted/20 p-3">
            <div className="flex items-center justify-between gap-2">
                <div className="flex items-center gap-2">
                    <Label htmlFor={`${uid}-add`}>{title}</Label>
                    {draft?.id && (
                        <Badge variant="outline" className="font-mono text-[10px]">
                            #{draft.id}
                        </Badge>
                    )}
                </div>
                <Switch id={`${uid}-add`} checked={isActive} onCheckedChange={handleToggle} />
            </div>
            <p className="text-xs text-muted-foreground">{t('declarative.channelHint')}</p>
            {isActive && draft && (
                <>
                    <div className="flex flex-wrap items-center gap-3">
                        <Label htmlFor={`${uid}-required`}>{t('bindings.required')}</Label>
                        <Switch
                            id={`${uid}-required`}
                            checked={draft.required}
                            onCheckedChange={(required) => updateActiveDraft({ required })}
                        />
                        <Select
                            value={draft.mode}
                            onValueChange={(mode: ChannelExtensionBindingInput['mode']) => updateActiveDraft({ mode })}
                        >
                            <SelectTrigger className="w-32" aria-label={t('bindings.mode')}>
                                <SelectValue />
                            </SelectTrigger>
                            <SelectContent>
                                <SelectItem value="enforce">{t('bindings.modes.enforce')}</SelectItem>
                                <SelectItem value="observe">{t('bindings.modes.observe')}</SelectItem>
                            </SelectContent>
                        </Select>
                        <Select
                            value={draft.on_mismatch}
                            onValueChange={(on_mismatch: ChannelExtensionBindingInput['on_mismatch']) => updateActiveDraft({ on_mismatch })}
                        >
                            <SelectTrigger className="w-44" aria-label={t('bindings.onMismatch')}>
                                <SelectValue />
                            </SelectTrigger>
                            <SelectContent>
                                <SelectItem value="skip_candidate">{t('bindings.onMismatches.skip_candidate')}</SelectItem>
                                <SelectItem value="reject_request">{t('bindings.onMismatches.reject_request')}</SelectItem>
                            </SelectContent>
                        </Select>
                    </div>
                    <DeclarativeConfigForm
                        schema={item.config_schema}
                        value={config}
                        fieldLabels={labels}
                        sources={sources}
                        onInherit={(key) => {
                            const next = { ...override };
                            delete next[key];
                            updateActiveDraft({ config_override_json: JSON.stringify(next) });
                        }}
                        onChange={(next) => {
                            const overrides = { ...override };
                            for (const key of new Set([...Object.keys(config), ...Object.keys(next)])) {
                                if (!Object.hasOwn(next, key)) delete overrides[key];
                                else if (!Object.is(config[key], next[key])) overrides[key] = next[key];
                            }
                            updateActiveDraft({ config_override_json: JSON.stringify(overrides) });
                        }}
                    />
                    <div className="space-y-1">
                        <Label htmlFor={`${uid}-quota`} className="text-xs font-medium">
                            {t('bindings.quotaJson')}
                        </Label>
                        <Input
                            id={`${uid}-quota`}
                            value={draft.quota_json ?? ''}
                            onChange={(e) => updateActiveDraft({ quota_json: e.target.value })}
                            placeholder='{"scope":"upstreamAccount","accountRef":"","maxCalls":100,"onUnknown":"skip_candidate"}'
                            className="h-9 rounded-xl font-mono text-xs"
                        />
                    </div>
                </>
            )}
        </section>
    );
}

export function DeclarativeLogContribution({ decision }: { decision: AttemptExtensionDecision }) {
    return <LogAttemptExtensionDecisionView decision={decision} declared />;
}

export function DeclarativeGenericSlotContribution({
    item,
    id,
    slotId,
}: {
    item: UIManifestItem;
    id: string;
    slotId: string;
}) {
    const { title } = useContributionLabels(item, id);
    return (
        <div
            data-octopus-declarative-slot={slotId}
            className="flex flex-wrap items-center justify-between gap-2 rounded-2xl border border-border/70 bg-card/80 px-3 py-2 text-xs"
        >
            <div className="flex items-center gap-2">
                <span className="font-medium text-foreground">{title}</span>
                <Badge variant="outline" className="font-mono text-[10px]">
                    {item.id}@{item.version}
                </Badge>
            </div>
            <span className="font-mono text-[10px] text-muted-foreground">{id}</span>
        </div>
    );
}
