import { useId, useState } from 'react';
import { useLocale, useTranslations } from 'use-intl';
import { type UIManifestItem, useUpdateExtensionConfig } from '@/api/extensions';
import type { ChannelExtensionBindingInput } from '@/api/channel';
import type { AttemptExtensionDecision } from '@/api/endpoints/log';
import type { ChannelFormData } from '@/components/modules/channel/Form';
import { toast } from '@/components/common/Toast';
import { Button } from '@/components/ui/button';
import { Label } from '@/components/ui/label';
import { Switch } from '@/components/ui/switch';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { DeclarativeConfigForm, LogAttemptExtensionDecisionView } from './declarative';
import { invalidConfigField } from './declarative-config';

function useContributionLabels(item: UIManifestItem, id: string) {
    const locale = useLocale();
    const messages = item.locales?.[locale] ?? item.locales?.en;
    const title = typeof messages?.[id] === 'string' ? messages[id] as string : item.name;
    const fields = messages?.config;
    const labels: Record<string, string> = {};
    if (fields && typeof fields === 'object' && !Array.isArray(fields)) {
        for (const [key, value] of Object.entries(fields)) if (typeof value === 'string') labels[key] = value;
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
    const setDraft = (next?: ChannelExtensionBindingInput) => onFormDataChange({ ...formData,
        extension_bindings: [...drafts.filter((entry) => entry.extension_id !== item.id), ...(next ? [next] : [])] });
    const override = draft?.config_override_json ? JSON.parse(draft.config_override_json) as Record<string, unknown> : {};
    const config = { ...item.config, ...override };
    const sources: Record<string, 'default' | 'instance' | 'binding'> = { ...item.config_sources };
    for (const key of Object.keys(override)) sources[key] = 'binding';
    return <section className="space-y-3 rounded-xl border bg-muted/20 p-3">
        <div className="flex items-center justify-between gap-2"><Label htmlFor={`${uid}-add`}>{title}</Label>
            <Switch id={`${uid}-add`} checked={Boolean(draft)} onCheckedChange={(checked) => setDraft(checked ? {
                extension_id: item.id, expected_revision: item.instance_revision, enabled: true,
                required: true, mode: 'enforce', on_mismatch: 'skip_candidate',
            } : undefined)} /></div>
        <p className="text-xs text-muted-foreground">{t('declarative.channelHint')}</p>
        {draft && <>
            <div className="flex flex-wrap items-center gap-3">
                <Label htmlFor={`${uid}-required`}>{t('bindings.required')}</Label><Switch id={`${uid}-required`} checked={draft.required} onCheckedChange={(required) => setDraft({ ...draft, required })} />
                <Select value={draft.mode} onValueChange={(mode: ChannelExtensionBindingInput['mode']) => setDraft({ ...draft, mode })}>
                    <SelectTrigger className="w-32" aria-label={t('bindings.mode')}><SelectValue /></SelectTrigger><SelectContent><SelectItem value="enforce">enforce</SelectItem><SelectItem value="observe">observe</SelectItem></SelectContent>
                </Select>
                <Select value={draft.on_mismatch} onValueChange={(on_mismatch: ChannelExtensionBindingInput['on_mismatch']) => setDraft({ ...draft, on_mismatch })}>
                    <SelectTrigger className="w-44" aria-label={t('bindings.onMismatch')}><SelectValue /></SelectTrigger><SelectContent><SelectItem value="skip_candidate">skip_candidate</SelectItem><SelectItem value="reject_request">reject_request</SelectItem></SelectContent>
                </Select>
            </div>
            <DeclarativeConfigForm schema={item.config_schema} value={config} fieldLabels={labels} sources={sources}
                onInherit={(key) => { const next = { ...override }; delete next[key]; setDraft({ ...draft, config_override_json: JSON.stringify(next) }); }}
                onChange={(next) => {
                    const overrides = { ...override };
                    for (const key of new Set([...Object.keys(config), ...Object.keys(next)])) {
                        if (!Object.hasOwn(next, key)) delete overrides[key];
                        else if (!Object.is(config[key], next[key])) overrides[key] = next[key];
                    }
                    setDraft({ ...draft, config_override_json: JSON.stringify(overrides) });
                }} />
        </>}
    </section>;
}

export function DeclarativeLogContribution({ decision }: { decision: AttemptExtensionDecision }) {
    return <LogAttemptExtensionDecisionView decision={decision} declared />;
}
