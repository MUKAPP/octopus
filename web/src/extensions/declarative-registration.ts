import { createElement } from 'react';
import type { UIManifestItem } from '@/api/extensions';
import type { ChannelAttempt } from '@/api/endpoints/log';
import type { ChannelFormData } from '@/components/modules/channel/Form';
import { extensionRegistry } from './registry';
import { DeclarativeSettingsContribution, DeclarativeChannelContribution, DeclarativeLogContribution } from './declarative-contributions';

/** 只使用宿主组件消费清单 ID；这里不导入包内代码。 */
export function registerDeclarativeUI(staging: ReturnType<typeof extensionRegistry.createStaging>, item: UIManifestItem) {
    const slots = { settings: 'settings.sections', channel_form: 'channel.form', log_panels: 'log.attempt.detail' };
    for (const [kind, slotId] of Object.entries(slots)) {
        const ids = item.declarative_ui?.[kind];
        if (!Array.isArray(ids)) continue;
        for (const id of new Set(ids.filter((value): value is string => typeof value === 'string' && value.length > 0))) {
            staging.slots.push({ id: `declarative:${kind}:${id}`, extensionId: item.id, extensionVersion: item.version, priority: item.priority, slotId,
                component: (context) => {
                    if (kind === 'settings') return createElement(DeclarativeSettingsContribution, { item, id, key: item.instance_revision });
                    if (kind === 'channel_form') return createElement(DeclarativeChannelContribution, { item, id, formData: context.formData as ChannelFormData, onFormDataChange: context.onFormDataChange as (data: ChannelFormData) => void });
                    const decision = (context.attempt as ChannelAttempt | undefined)?.extension_decision;
                    return decision?.extension_id === item.id ? createElement(DeclarativeLogContribution, { decision }) : null;
                },
            });
        }
    }
}
