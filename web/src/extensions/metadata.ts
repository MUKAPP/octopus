import type { SlotMetadata } from './registry';

export interface DeprecatedTargetAlias {
    replacement: string;
    sinceVersion: string;
    note?: string;
}

/** 已废弃组件目标 ID 的版本化别名映射，供注册表解析与升级迁移提示使用。 */
export const DEPRECATED_TARGET_ALIASES: Record<string, DeprecatedTargetAlias> = {
    'core.shell': {
        replacement: 'core.layout.shell',
        sinceVersion: '1.0.0',
        note: 'Use core.layout.shell instead of core.shell.',
    },
    'core.channel.dialog': {
        replacement: 'core.channel.edit.dialog',
        sinceVersion: '1.0.0',
        note: 'Use core.channel.edit.dialog instead of core.channel.dialog.',
    },
    'core.channel.form': {
        replacement: 'core.channel.edit.form',
        sinceVersion: '1.0.0',
        note: 'Use core.channel.edit.form instead of core.channel.form.',
    },
};

/** 公开属性结构仅描述类型，不包含表单值、日志正文或渠道凭据。 */
export const CORE_TARGET_PROPS: Record<string, Record<string, string>> = {
    'core.layout.shell': { routes: 'Route[]', activeId: 'string', navigate: '(id: string) => void', content: 'ReactNode', actions: 'ReactNode' },
    'core.layout.navbar': {},
    'core.layout.header': { actions: 'ReactNode' },
    'core.layout.toolbar': { actions: 'ReactNode' },
    'core.home.activity': {},
    'core.home.hourlyChart': {},
    'core.channel.card': { channel: 'Channel', stats: 'StatsMetricsFormatted', layout: '"grid" | "list"' },
    'core.channel.card.header': { channel: 'Channel' },
    'core.channel.card.actions': { channel: 'Channel', isPending: 'boolean', onEnabledChange: '(enabled: boolean) => void' },
    'core.channel.edit.dialog': { channel: 'Channel', stats: 'StatsMetricsFormatted', maxWidth: 'CSS max-width (optional)' },
    'core.channel.edit.form': {
        formData: 'ChannelFormData', onFormDataChange: '(data: ChannelFormData) => void', onSubmit: '(event: FormEvent) => void',
        isPending: 'boolean', submitText: 'string', pendingText: 'string', onCancel: '() => void (optional)',
        cancelText: 'string (optional)', idPrefix: 'string (optional)', formId: 'string (optional)', hideFooter: 'boolean (optional)', allowZeroRateMultiplier: 'boolean (optional)',
    },
    'core.channel.paramAppend': { value: 'string', onChange: '(value: string) => void', idPrefix: 'string' },
    'core.log.item': { log: 'RelayLog' },
    'core.log.detail': { instanceId: 'string', children: 'ReactNode' },
    'core.log.request': { log: 'RelayLog', children: 'ReactNode', mode: '"regular" | "raw"', attemptIndex: 'number (optional)' },
    'core.log.response': { log: 'RelayLog', children: 'ReactNode', mode: '"regular" | "raw"', attemptIndex: 'number (optional)' },
};

export const CORE_SLOTS: SlotMetadata[] = [
    { id: 'app.nav', propsSchema: { routes: 'Route[]', activeId: 'string', navigate: '(id: string) => void' } },
    { id: 'app.routes', propsSchema: { routes: 'Route[]', activeId: 'string', navigate: '(id: string) => void' } },
    { id: 'settings.sections', propsSchema: {} },
    { id: 'channel.form', propsSchema: { formData: 'ChannelFormData', onFormDataChange: '(data: ChannelFormData) => void', idPrefix: 'string' } },
    { id: 'channel.form.advanced', propsSchema: { formData: 'ChannelFormData', onFormDataChange: '(data: ChannelFormData) => void' } },
    { id: 'channel.card.footer', propsSchema: { channel: 'Channel', stats: 'StatsMetricsFormatted' } },
    { id: 'group.form', propsSchema: { formData: 'GroupEditorValues', onFormDataChange: '(data: GroupEditorValues) => void' } },
    { id: 'log.attempt.detail', propsSchema: { attempt: 'RelayAttempt', log: 'RelayLog' } },
    { id: 'log.request.detail', propsSchema: { log: 'RelayLog' } },
    { id: 'toolbar.actions', propsSchema: {} },
    { id: 'home.cards', propsSchema: {} },
    { id: 'analytics.dimensions', propsSchema: { filters: 'AnalyticsFilters', analyticsQuery: 'AnalyticsQuery', dimensionsQuery: 'DimensionsQuery' } },
];
