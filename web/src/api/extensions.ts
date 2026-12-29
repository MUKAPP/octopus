import { useMutation, useQuery, useQueryClient, type QueryClient } from '@tanstack/react-query';
import { apiRequest } from './client';

export interface ExtensionRecord {
    id: string;
    name: string;
    version: string;
    runtime: string;
    enabled: boolean;
    priority: number;
    package_path: string;
    content_digest: string;
    api_version: string;
    revision: number;
    manifest_json: string;
    config_json: string;
    granted_permissions_json: string;
    config_schema_version?: string;
    installed_at: number;
    updated_at: number;
}

export interface ExtensionListItem {
    extension: ExtensionRecord;
    available: boolean;
    unavailable_reason?: string;
    ui_asset_digest?: string;
}

export interface ExtensionListResponse {
    revision: number;
    items: ExtensionListItem[];
}

export interface ExtensionRelease {
    id: number;
    extension_id: string;
    version: string;
    content_digest: string;
    package_path: string;
    manifest_json: string;
    config_json: string;
    granted_permissions_json: string;
    revision: number;
    created_at: number;
}

export interface ExtensionBinding {
    id: number;
    extension_id: string;
    scope_type: 'global' | 'channel' | 'group' | 'model' | 'api_key' | 'composite';
    scope_id: string;
    scope_generation?: number;
    scope_generations_json?: string;
    match_json?: string;
    enabled: boolean;
    required: boolean;
    mode: 'enforce' | 'observe';
    on_mismatch: 'skip_candidate' | 'reject_request';
    config_override_json?: string;
    quota_json?: string;
    revision: number;
    created_at: number;
    updated_at: number;
    status?: 'active' | 'disabled' | 'invalid';
    status_reason?: 'invalid_match' | 'missing_resource' | 'missing_extension' | 'extension_unavailable' | 'invalid_config' | 'stale_resource_generation';
    valid?: boolean;
}

export interface ExtensionConfiguration {
    version: number;
    exported_at?: string;
    extensions?: {
        id: string;
        version: string;
        content_digest: string;
        revision: number;
        config: Record<string, unknown>;
    }[];
    bindings?: Omit<ExtensionBinding, 'created_at' | 'updated_at' | 'status' | 'status_reason' | 'valid'>[];
}

export interface ConfigurationImportResult {
    applied_extensions?: string[];
    skipped_extensions?: string[];
    created_bindings?: number[];
    updated_bindings?: number[];
}

export function useExportExtensionConfiguration() {
    return useMutation({
        mutationFn: () => apiRequest<ExtensionConfiguration>('/api/v1/extensions/configuration/export'),
    });
}

export function useImportExtensionConfiguration() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: (payload: ExtensionConfiguration) => apiRequest<ConfigurationImportResult>(
            '/api/v1/extensions/configuration/import', { method: 'POST', body: payload },
        ),
        // 导入不触发已授权同页模块重载；管理员可另行点击刷新应用 UI 配置。
        onSuccess: () => {
            void queryClient.invalidateQueries({
                queryKey: extensionQueryKeys.all,
                predicate: (query) => query.queryKey[1] !== 'ui-manifest',
            });
        },
    });
}

export interface ExtensionDetailResponse {
    extension: ExtensionRecord;
    available: boolean;
    unavailable_reason?: string;
    ui_asset_digest?: string;
    releases: ExtensionRelease[];
    bindings: ExtensionBinding[];
}

export interface ScannedPackage {
    id: string;
    version: string;
    package_path: string;
    content_digest: string;
    ui_asset_digest?: string;
    manifest: {
        apiVersion: string;
        kind: string;
        metadata: {
            id: string;
            name: string;
            version: string;
            description?: string;
        };
        runtime?: {
            type?: string;
            entrypoint?: string;
            timeoutMs?: number;
        };
        permissions?: string[];
        hooks?: string[];
        priority?: number;
        config?: Record<string, unknown>;
        configSchema?: Record<string, unknown>;
        ui?: Record<string, unknown>;
    };
    has_server_code: boolean;
    has_ui: boolean;
}

export interface ScanExtensionsResponse {
    packages: ScannedPackage[];
    warnings?: string[];
}

export interface ExtensionUIGrant {
    id: number;
    extension_id: string;
    surface: 'admin' | 'apikey';
    version: string;
    asset_digest: string;
    sdk_major_version: number;
    trust_mode: 'declarative' | 'isolated' | 'trusted-page';
    capabilities_json: string;
    enabled: boolean;
    approved_by: string;
    approved_at: number;
    revoked_revision: number;
    updated_at: number;
}

export interface UIClientManifest {
    entrypoint: string;
    apiVersion: number;
    trust: string;
    surfaces: string[];
    capabilities?: string[];
    requiredTargets?: string[];
    optionalTargets?: string[];
    contentMode?: 'default' | 'custom';
}

export interface UIManifestItem {
    id: string;
    name: string;
    version: string;
    priority: number;
    surface: 'admin' | 'apikey';
    trust_mode: 'declarative' | 'isolated' | 'trusted-page';
    asset_digest: string;
    sdk_major_version: number;
    capabilities: string[];
    client?: UIClientManifest;
    client_entry_url?: string;
    declarative_ui?: Record<string, unknown>;
    config?: Record<string, unknown>;
    config_schema?: Record<string, unknown>;
    instance_revision: number;
    config_sources?: Record<string, 'default' | 'instance'>;
    locales?: Record<string, Record<string, unknown>>;
}

export interface UIUnavailableItem {
    id: string;
    version: string;
    reason: string;
}

export interface UIManifestResponse {
    disabled: boolean;
    revision: number;
    surface: 'admin' | 'apikey';
    extensions: UIManifestItem[];
    unavailable?: UIUnavailableItem[];
}

export interface ExtensionAudit {
    id: number;
    request_id: number;
    extension_id: string;
    extension_version: string;
    binding_id: number;
    binding_revision: number;
    candidate_channel_id: number;
    candidate_key_id: number;
    dispatch_id?: string;
    hook: string;
    mode: string;
    decision: string;
    reason?: string;
    original_model?: string;
    algorithm_version?: string;
    fields_json?: string;
    duration_ms: number;
    error_code?: string;
    created_at: number;
}

export interface ExtensionHookMetrics {
    extension_id: string;
    hook: string;
    total_calls: number;
    error_calls: number;
    error_rate: number;
    duration_ms_p50: number;
    duration_ms_p95: number;
    duration_ms_p99: number;
    skip_counts_by_reason?: Record<string, number>;
    custom_metrics?: Record<string, number>;
}

export interface ExtensionRouteMetrics {
    evaluations: number;
    exhausted: number;
    exhausted_rate: number;
}

export interface ExtensionQuotaMetrics {
    charged_calls: number;
    completed_calls: number;
    failed_calls: number;
    unknown_calls: number;
    upstream_discrepancy_count: number;
}

export interface ExtensionEventBusMetrics {
    enqueued: number;
    processed: number;
    dropped: number;
}

export interface ExtensionMetricsResponse {
    collected_at?: number;
    hooks?: ExtensionHookMetrics[];
    hook_metrics?: ExtensionHookMetrics[];
    route?: ExtensionRouteMetrics;
    quota?: ExtensionQuotaMetrics;
    events?: ExtensionEventBusMetrics;
    route_evaluations?: number;
    route_exhausted?: number;
    exhausted_rate?: number;
    quota_charged_calls?: number;
    quota_completed_calls?: number;
    quota_failed_calls?: number;
    quota_unknown_calls?: number;
    quota_upstream_discrepancy_count?: number;
}

export interface RoutingPolicyRecord {
    id: string;
    version: number;
    name?: string;
    enabled: boolean;
    priority: number;
    policy_yaml?: string;
    policy_json: string;
    revision: number;
    created_at: number;
    updated_at: number;
}

export interface RoutingPolicyUpsertInput {
    policy_yaml?: string;
    policy?: Record<string, unknown>;
    policy_json?: string;
    enabled?: boolean;
    priority?: number;
    expected_revision?: number;
}

export interface RoutingPolicyExportPayload {
    version?: number;
    exported_at?: string;
    policies: Array<{
        id?: string;
        policy_yaml?: string;
        policy_json?: string;
        enabled?: boolean;
        priority?: number;
        revision?: number;
    }>;
}

export interface RoutingPolicyImportResult {
    created?: string[];
    updated?: string[];
    errors?: Array<{ id?: string; error: string }>;
}

export interface ExtensionQuotaState {
    id: number;
    extension_id: string;
    quota_scope_id: string;
    session_ref: string;
    charged_calls: number;
    reserved_calls: number;
    completed_calls: number;
    status: string;
    created_at: number;
    updated_at: number;
}

export interface DryRunInput {
    extension_id: string;
    version?: string;
    compare_version?: string;
    stage?: string;
    protocol: string;
    request_id?: number;
    attempt_index?: number;
    request_model?: string;
    channel_id?: number;
    group_id?: number;
    headers?: Record<string, string>;
    body?: string;
    truncated?: boolean;
    config_override?: Record<string, unknown>;
    quota_snapshot?: {
        chargedCalls: number;
        reservedCalls: number;
        maxCalls: number;
    };
}

export interface DryRunResult {
    extension_id: string;
    version: string;
    stage: string;
    source: string;
    protocol: string;
    session: {
        available: boolean;
        trusted: boolean;
        source?: string;
        ref?: string;
    };
    analysis: Record<string, unknown>;
    decision?: {
        action: string;
        reason?: string;
        message?: string;
        audit?: Record<string, unknown>;
        patch?: unknown[];
    };
    patched_body?: string;
    patch_error?: string;
    quota_status: string;
    duration_ms: number;
    error?: string;
    compare?: DryRunResult;
    compare_field_diff?: string[];
}

export const DANGEROUS_PERMISSIONS = new Set([
    'request.write.raw',
    'request.write.outbound',
    'route.reject',
    'state.kv.write',
    'response.write',
    'stream.write',
]);

export const extensionQueryKeys = {
    all: ['extensions'] as const,
    list: () => ['extensions', 'list'] as const,
    // 安装和配置变更不会修改磁盘上的包，刷新管理数据时不必重新扫描。
    packages: ['extension-packages'] as const,
    detail: (id: string) => ['extensions', 'detail', id] as const,
    bindings: (extId?: string) => ['extensions', 'bindings', extId ?? ''] as const,
    uiGrants: (extId?: string) => ['extensions', 'ui-grants', extId ?? ''] as const,
    adminUIManifest: ['extensions', 'ui-manifest', 'admin'] as const,
    audits: (extId?: string, requestId?: number) => ['extensions', 'audits', extId ?? '', requestId ?? 0] as const,
    quotas: (extId?: string) => ['extensions', 'quotas', extId ?? ''] as const,
    providers: () => ['extensions', 'providers'] as const,
    metrics: () => ['extensions', 'metrics'] as const,
    policies: () => ['extensions', 'policies'] as const,
};

export interface ExtensionProviderInfo {
    point: string;
    default_provider: string;
    active_extension_id?: string;
    active_extension_version?: string;
    overridden: boolean;
    disabled: boolean;
    scoped: boolean;
    conflict: boolean;
    selected_extension_id: string;
    revision: number;
    candidates: { extension_id: string; version: string; scope: string; operation: string; available: boolean; active: boolean }[];
}

// 按实际贡献分组，利用 React Query 的结构共享忽略仅后端 revision 变化的刷新。
function selectAdminUI(manifest: UIManifestResponse) {
    const items = manifest.disabled ? [] : manifest.extensions;
    return {
        trusted: items.filter((item) => item.trust_mode === 'trusted-page'),
        hosted: items.filter((item) => item.trust_mode !== 'trusted-page'),
        unavailable: manifest.disabled ? [] : (manifest.unavailable ?? []),
    };
}

export function useAdminUIManifest(enabled: boolean) {
    return useQuery({
        queryKey: extensionQueryKeys.adminUIManifest,
        queryFn: ({ signal }) => apiRequest<UIManifestResponse>('/api/v1/extensions/ui/manifest', {
            params: { surface: 'admin' },
            signal,
        }),
        select: selectAdminUI,
        enabled,
        staleTime: 0,
        gcTime: 0,
        refetchOnWindowFocus: true,
        retry: false,
        networkMode: 'always',
    });
}

// 撤销已成功时立即移除，不能因后续清单请求缓慢或失败继续使用已撤销的授权。
function removeAdminUI(queryClient: QueryClient, id: string) {
    queryClient.setQueryData<UIManifestResponse>(extensionQueryKeys.adminUIManifest, (manifest) =>
        manifest && { ...manifest, extensions: manifest.extensions.filter((item) => item.id !== id) },
    );
}

export function useExtensionList() {
    return useQuery({
        queryKey: extensionQueryKeys.list(),
        queryFn: () => apiRequest<ExtensionListResponse>('/api/v1/extensions'),
    });
}

export function useExtensionDetail(id: string | null) {
    return useQuery({
        queryKey: extensionQueryKeys.detail(id ?? ''),
        queryFn: () => apiRequest<ExtensionDetailResponse>(`/api/v1/extensions/${encodeURIComponent(id!)}`),
        enabled: Boolean(id),
    });
}

export function useScanExtensions(enabled: boolean) {
    return useQuery({
        queryKey: extensionQueryKeys.packages,
        queryFn: ({ signal }) => apiRequest<ScanExtensionsResponse>('/api/v1/extensions/scan', {
            method: 'POST', body: {}, signal,
        }),
        enabled,
        staleTime: 0,
        gcTime: 0,
        retry: false,
        networkMode: 'always',
    });
}

type ExpectedRevision = { expected_revision: number };

export function useInstallExtension() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: (payload: ExpectedRevision & {
            id: string;
            version: string;
            expected_digest?: string;
            granted_permissions: string[];
            config?: Record<string, unknown>;
            enable: boolean;
        }) => apiRequest<ExtensionRecord>('/api/v1/extensions/install', { method: 'POST', body: payload }),
        onSuccess: () => {
            void queryClient.invalidateQueries({ queryKey: extensionQueryKeys.all });
        },
    });
}

export function useEnableExtension() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: ({ id, enabled, expected_revision }: ExpectedRevision & { id: string; enabled: boolean }) =>
            apiRequest<ExtensionRecord>(`/api/v1/extensions/${encodeURIComponent(id)}/enable`, {
                method: 'POST',
                body: { enabled, expected_revision },
            }),
        onSuccess: () => {
            void queryClient.invalidateQueries({ queryKey: extensionQueryKeys.all });
        },
    });
}

export function useUpdateExtensionConfig() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: ({ id, config, expected_revision }: ExpectedRevision & { id: string; config: Record<string, unknown> }) =>
            apiRequest<ExtensionRecord>(`/api/v1/extensions/${encodeURIComponent(id)}/config`, {
                method: 'PUT',
                body: { config, expected_revision },
            }),
        onSuccess: () => {
            void queryClient.invalidateQueries({ queryKey: extensionQueryKeys.all });
        },
    });
}

export function useUpdateExtensionPermissions() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: ({ id, permissions, expected_revision }: ExpectedRevision & { id: string; permissions: string[] }) =>
            apiRequest<ExtensionRecord>(`/api/v1/extensions/${encodeURIComponent(id)}/permissions`, {
                method: 'POST',
                body: { permissions, expected_revision },
            }),
        onSuccess: () => {
            void queryClient.invalidateQueries({ queryKey: extensionQueryKeys.all });
        },
    });
}

export function useRollbackExtension() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: ({ id, version, expected_revision }: ExpectedRevision & { id: string; version: string }) =>
            apiRequest<ExtensionRecord>(`/api/v1/extensions/${encodeURIComponent(id)}/rollback`, {
                method: 'POST',
                body: { version, expected_revision },
            }),
        onSuccess: () => {
            void queryClient.invalidateQueries({ queryKey: extensionQueryKeys.all });
        },
    });
}

export function useUninstallExtension() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: ({ id, expected_revision }: { id: string } & ExpectedRevision) =>
            apiRequest<null>(`/api/v1/extensions/${encodeURIComponent(id)}`, {
                method: 'DELETE',
                params: { expected_revision },
                headers: { 'Content-Type': 'application/json' },
                body: {},
            }),
        onSuccess: (_, { id }) => {
            removeAdminUI(queryClient, id);
            void queryClient.invalidateQueries({ queryKey: extensionQueryKeys.all });
        },
    });
}

export function useExtensionBindings(extId?: string) {
    return useQuery({
        queryKey: extensionQueryKeys.bindings(extId),
        queryFn: () =>
            apiRequest<ExtensionBinding[]>('/api/v1/extensions/bindings', {
                params: extId ? { extension_id: extId } : undefined,
            }),
    });
}

export function useCreateExtensionBinding() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: (payload: Partial<ExtensionBinding> & ExpectedRevision) =>
            apiRequest<ExtensionBinding>('/api/v1/extensions/bindings', { method: 'POST', body: payload }),
        onSuccess: () => {
            void queryClient.invalidateQueries({ queryKey: extensionQueryKeys.all });
        },
    });
}

export function useUpdateExtensionBinding() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: ({ id, payload }: { id: number; payload: Partial<ExtensionBinding> & ExpectedRevision }) =>
            apiRequest<ExtensionBinding>(`/api/v1/extensions/bindings/${id}`, { method: 'PUT', body: payload }),
        onSuccess: () => {
            void queryClient.invalidateQueries({ queryKey: extensionQueryKeys.all });
        },
    });
}

export function useDeleteExtensionBinding() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: ({ id, expected_revision }: { id: number } & ExpectedRevision) =>
            apiRequest<null>(`/api/v1/extensions/bindings/${id}`, {
                method: 'DELETE',
                params: { expected_revision },
                headers: { 'Content-Type': 'application/json' },
                body: {},
            }),
        onSuccess: () => {
            void queryClient.invalidateQueries({ queryKey: extensionQueryKeys.all });
        },
    });
}

export function useExtensionUIGrants(extId?: string) {
    return useQuery({
        queryKey: extensionQueryKeys.uiGrants(extId),
        queryFn: () =>
            apiRequest<ExtensionUIGrant[]>('/api/v1/extensions/ui/grants', {
                params: extId ? { extension_id: extId } : undefined,
            }),
    });
}

export function useApproveUIGrant() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: (payload: ExpectedRevision & {
            extension_id: string;
            version: string;
            surface: 'admin' | 'apikey';
            expected_asset_digest?: string;
            trust_mode: 'declarative' | 'isolated' | 'trusted-page';
            capabilities?: string[];
            enabled: boolean;
        }) =>
            apiRequest<ExtensionUIGrant>(
                `/api/v1/extensions/${encodeURIComponent(payload.extension_id)}/ui/grant`,
                { method: 'POST', body: payload },
            ),
        onSuccess: () => {
            void queryClient.invalidateQueries({ queryKey: extensionQueryKeys.all });
        },
    });
}

export function useRevokeUIGrant() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: ({ id, surface, expected_revision }: ExpectedRevision & { id: string; surface: 'admin' | 'apikey' }) =>
            apiRequest<ExtensionUIGrant>(
                `/api/v1/extensions/${encodeURIComponent(id)}/ui/revoke`,
                { method: 'POST', body: { surface, expected_revision } },
            ),
        onSuccess: (_, { id, surface }) => {
            if (surface === 'admin') removeAdminUI(queryClient, id);
            void queryClient.invalidateQueries({ queryKey: extensionQueryKeys.all });
        },
    });
}

export function useExtensionAudits(extId?: string, requestId?: number) {
    return useQuery({
        queryKey: extensionQueryKeys.audits(extId, requestId),
        queryFn: () => {
            const params: Record<string, string | number> = { limit: 100 };
            if (extId) params.extension_id = extId;
            if (requestId && requestId > 0) params.request_id = requestId;
            return apiRequest<ExtensionAudit[]>('/api/v1/extensions/audits', { params });
        },
    });
}

export function useRequestExtensionAudits(requestId?: number, enabled = true) {
    return useQuery({
        queryKey: extensionQueryKeys.audits(undefined, requestId),
        queryFn: () =>
            apiRequest<ExtensionAudit[]>('/api/v1/extensions/audits', {
                params: { request_id: requestId!, limit: 100 },
            }),
        enabled: enabled && Boolean(requestId && requestId > 0),
    });
}

export function useExtensionMetrics() {
    return useQuery({
        queryKey: extensionQueryKeys.metrics(),
        queryFn: () => apiRequest<ExtensionMetricsResponse>('/api/v1/extensions/metrics'),
    });
}

export function useExtensionPolicies() {
    return useQuery({
        queryKey: extensionQueryKeys.policies(),
        queryFn: () => apiRequest<RoutingPolicyRecord[]>('/api/v1/extensions/policies'),
    });
}

export function useSaveExtensionPolicy() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: (payload: RoutingPolicyUpsertInput) =>
            apiRequest<RoutingPolicyRecord>('/api/v1/extensions/policies', {
                method: 'POST',
                body: payload,
            }),
        onSuccess: () => {
            void queryClient.invalidateQueries({ queryKey: extensionQueryKeys.all });
        },
    });
}

export function useDeleteExtensionPolicy() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: ({ id, expected_revision }: { id: string } & ExpectedRevision) =>
            apiRequest<null>(`/api/v1/extensions/policies/${encodeURIComponent(id)}`, {
                method: 'DELETE',
                params: { expected_revision },
                headers: { 'Content-Type': 'application/json' },
                body: {},
            }),
        onSuccess: () => {
            void queryClient.invalidateQueries({ queryKey: extensionQueryKeys.all });
        },
    });
}

export function useExportExtensionPolicies() {
    return useMutation({
        mutationFn: () => apiRequest<RoutingPolicyExportPayload>('/api/v1/extensions/policies/export'),
    });
}

export function useImportExtensionPolicies() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: (payload: RoutingPolicyExportPayload | Record<string, unknown>) =>
            apiRequest<RoutingPolicyImportResult>('/api/v1/extensions/policies/import', {
                method: 'POST',
                body: payload,
            }),
        onSuccess: () => {
            void queryClient.invalidateQueries({ queryKey: extensionQueryKeys.all });
        },
    });
}

export function useExtensionQuotas(extId?: string) {
    return useQuery({
        queryKey: extensionQueryKeys.quotas(extId),
        queryFn: () =>
            apiRequest<ExtensionQuotaState[]>('/api/v1/extensions/quota', {
                params: extId ? { extension_id: extId, limit: 100 } : { limit: 100 },
            }),
    });
}

export function useDryRunExtension() {
    return useMutation({
        mutationFn: (payload: DryRunInput) =>
            apiRequest<DryRunResult>('/api/v1/extensions/dry-run', { method: 'POST', body: payload }),
    });
}

export function useExtensionProviders() {
    return useQuery({
        queryKey: extensionQueryKeys.providers(),
        queryFn: () => apiRequest<ExtensionProviderInfo[]>('/api/v1/extensions/providers'),
    });
}

export function useSelectExtensionProvider() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: ({ point, extension_id, expected_revision }: {
            point: string; extension_id: string; expected_revision: number;
        }) => apiRequest(`/api/v1/extensions/providers/${encodeURIComponent(point)}`, {
            method: 'PUT', body: { extension_id, expected_revision },
        }),
        onSuccess: () => { void queryClient.invalidateQueries({ queryKey: extensionQueryKeys.all }); },
    });
}

export function invokeExtensionAction(
    id: string,
    action: string,
    payload?: Record<string, unknown>,
) {
    return apiRequest<unknown>(
        `/api/v1/extensions/${encodeURIComponent(id)}/actions/${encodeURIComponent(action)}`,
        {
            method: 'POST',
            body: payload ?? {},
        },
    );
}
