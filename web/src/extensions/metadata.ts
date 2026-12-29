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

const modelRow = { model: 'LLMInfo', active: 'LLMPrice', layout: '"grid" | "list"' };
const groupMember = {
    member: 'SelectedMember', index: 'number', groupId: 'number | undefined',
    onWeightChange: '((weight: number) => void) | undefined',
};
const logModel = {
    logId: 'number', kind: '"request" | "upstream"', model: 'string', channelId: 'number', state: 'string',
};

/** 每个区域都保留可包装的原始子树；组件与相邻插槽复用同一份业务参数声明。 */
export const REGION_PROPS: Record<string, Record<string, string>> = {
    'core.model.row': modelRow,
    'core.model.rate': { ...modelRow, rateKey: '"input" | "output" | "cache_read" | "cache_write"', price: 'number | null' },
    'core.group.member.model': groupMember,
    'core.log.model': logModel,
    'core.log.metrics': { logId: 'number', inputTokens: 'number', outputTokens: 'number', cost: 'number', durationMs: 'number' },
    'core.settings.info': {},
    'core.settings.appearance': {},
    'core.settings.theme': { value: '"light" | "dark" | "system"', onChange: '(theme: Theme) => void' },
    'core.settings.language': { value: '"zh_hans" | "zh_hant" | "en"', onChange: '(locale: Locale) => void' },
    'core.settings.account': {},
    'core.settings.system': {},
    'core.settings.circuitBreaker': {},
    'core.settings.apiKey': {},
    'core.settings.llmPrice': {},
    'core.settings.llmSync': {},
    'core.settings.log': {},
    'core.settings.backup': {},
    'core.home.metric': { metric: '"requests" | "cost" | "concurrency" | "gateway"', value: 'number | null' },
    'core.analytics.metric': { metric: '"request_count" | "total_token" | "total_cost" | "success_rate"', value: 'number | undefined' },
};

/** 无贡献时插槽不挂载，检查器通过这份关联仍能从所在区域找到它。 */
export const RELATED_SLOTS: Record<string, string[]> = {
    'core.model.row': ['model.row.actions'],
    'core.model.rate': ['model.row.actions'],
    'core.group.member.model': ['group.member.actions'],
    'core.log.model': ['log.model.before', 'log.model.after'],
    'core.channel.card': ['channel.card.footer'],
    'core.channel.card.header': ['channel.card.footer'],
    'core.channel.edit.form': ['channel.form', 'channel.form.advanced'],
    'core.layout.toolbar': ['toolbar.actions'],
    'core.layout.navbar': ['app.nav'],
    'core.page.setting': ['settings.sections'],
    'core.page.home': ['home.cards'],
    'core.page.analytics': ['analytics.dimensions'],
};

export const CORE_SLOTS: SlotMetadata[] = [
    { id: 'model.row.actions', propsSchema: { ...modelRow, openEditor: '() => void' } },
    { id: 'group.member.actions', propsSchema: groupMember },
    { id: 'log.model.before', propsSchema: logModel },
    { id: 'log.model.after', propsSchema: logModel },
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
