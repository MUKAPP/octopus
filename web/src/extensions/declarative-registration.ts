import { createElement } from 'react';
import type { UIManifestItem } from '@/api/extensions';
import type { ChannelAttempt } from '@/api/endpoints/log';
import type { ChannelFormData } from '@/components/modules/channel/Form';
import { extensionRegistry } from './registry';
import {
    DeclarativeSettingsContribution,
    DeclarativeChannelContribution,
    DeclarativeLogContribution,
    DeclarativeGenericSlotContribution,
} from './declarative-contributions';

const DECLARATIVE_SLOTS: Record<string, string> = {
    settings: 'settings.sections',
    channel_form: 'channel.form',
    channel_form_advanced: 'channel.form.advanced',
    channel_card_footer: 'channel.card.footer',
    group_form: 'group.form',
    log_panels: 'log.attempt.detail',
    log_request_detail: 'log.request.detail',
    toolbar_actions: 'toolbar.actions',
    home_cards: 'home.cards',
    analytics_dimensions: 'analytics.dimensions',
    app_nav: 'app.nav',
    app_routes: 'app.routes',
};

/** 只使用宿主组件消费清单 ID；这里不导入包内代码。 */
export function registerDeclarativeUI(staging: ReturnType<typeof extensionRegistry.createStaging>, item: UIManifestItem) {
    for (const [kind, slotId] of Object.entries(DECLARATIVE_SLOTS)) {
        const ids = item.declarative_ui?.[kind];
        if (!Array.isArray(ids)) continue;
        const normalizedIds = ids
            .map((value) => {
                if (typeof value === 'string') return value;
                if (value && typeof value === 'object' && typeof (value as { id?: unknown }).id === 'string') {
                    return (value as { id: string }).id;
                }
                return '';
            })
            .filter((value) => value.length > 0);
        for (const id of new Set(normalizedIds)) {
            staging.slots.push({
                id: `declarative:${kind}:${id}`,
                extensionId: item.id,
                extensionVersion: item.version,
                priority: item.priority,
                slotId,
                component: (context) => {
                    if (kind === 'settings') {
                        return createElement(DeclarativeSettingsContribution, { item, id, key: item.instance_revision });
                    }
                    if (kind === 'channel_form') {
                        return createElement(DeclarativeChannelContribution, {
                            item,
                            id,
                            formData: context.formData as ChannelFormData,
                            onFormDataChange: context.onFormDataChange as (data: ChannelFormData) => void,
                        });
                    }
                    if (kind === 'log_panels') {
                        const decision = (context.attempt as ChannelAttempt | undefined)?.extension_decision;
                        return decision?.extension_id === item.id
                            ? createElement(DeclarativeLogContribution, { decision })
                            : null;
                    }
                    return createElement(DeclarativeGenericSlotContribution, { item, id, slotId });
                },
            });
        }
    }
}
