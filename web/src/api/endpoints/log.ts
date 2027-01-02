import type { InfiniteData } from '@tanstack/react-query';
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { apiRequest, ApiError } from '../client';
import { logger } from '@/lib/logger';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { resolveAppURL } from '@/lib/base-url';

/** 日志请求的生命周期状态。 */
export type RequestState = 'running' | 'committed' | 'success' | 'failed' | 'canceled';

/** 正文预览中被省略字段的损失记录；path 为 JSON Pointer，根为 ""。 */
export interface LogContentOmission {
    path: string;
    kind: 'string' | 'array' | 'object' | 'binary';
    original_bytes?: number;
    stored_bytes?: number;
    original_items?: number;
    stored_items?: number;
}

/** 响应正文保存大小与损失元数据；请求侧与旧数据不提供。 */
export interface LogContentPreview {
    original_bytes: number;
    stored_bytes: number;
    format: 'json' | 'text';
    reason?: 'size_limit' | 'invalid_utf8';
    omissions?: LogContentOmission[];
    omitted_details?: number;
}

/** 概览流发送的单条日志（正文和尝试详情可能按需补充）。 */
export interface RelayLogOverview {
    debug_enabled?: boolean;
    id: number;
    state: RequestState;
    started_at: string;
    completed_at?: string;
    duration: number;
    request_model: string;
    actual_model: string;
    upstream_model_name?: string;
    response_model_name?: string;
    upstream_status_code?: number;
    client_protocol: string;
    reasoning_effort?: string;
    stream: boolean;
    final_channel_name: string;
    final_rate_multiplier?: number;
    rate_multiplier?: number;
    input_tokens: number;
    output_tokens: number;
    cache_read_tokens: number;
    cache_write_tokens: number;
    total_cost: number;
    error?: string;
    attempts?: unknown[];
    history?: unknown[];
    request_api_key_name?: string;
    request_content?: string;
    response_content?: string;
    response_content_preview?: LogContentPreview;
}

/** 详情流中的一次渠道尝试。 */
export interface RelayAttemptEvent {
    attempt_index: number;
    channel_name: string;
    model_name: string;
    error?: string;
    upstream_status_code?: number;
    status?: string;
    duration?: number;
    rate_multiplier?: number;
    sticky?: boolean;
    channel_id?: number;
    channel_key_id?: number;
    channel_key_remark?: string;
}

function asRecord(value: unknown): Record<string, unknown> | null {
    return value && typeof value === 'object' ? value as Record<string, unknown> : null;
}

function numberValue(value: unknown, fallback = 0): number {
    const result = typeof value === 'number' ? value : Number(value);
    return Number.isFinite(result) ? result : fallback;
}

function stringValue(value: unknown, fallback = ''): string {
    return typeof value === 'string' ? value : value == null ? fallback : String(value);
}

function boolValue(value: unknown, fallback = false): boolean {
    return typeof value === 'boolean' ? value : fallback;
}

function timestampSeconds(value: unknown, fallback = 0): number {
    if (typeof value === 'number') {
        return value > 1e12 ? value / 1000 : value;
    }
    if (typeof value === 'string') {
        const parsed = Date.parse(value);
        if (Number.isFinite(parsed)) return parsed / 1000;
        const numeric = Number(value);
        if (Number.isFinite(numeric)) return numeric > 1e12 ? numeric / 1000 : numeric;
    }
    return fallback;
}

/** Go time.Duration 以纳秒序列化；概览时长统一转换为毫秒。 */
function durationNanosecondsToMilliseconds(value: unknown): number {
    const duration = numberValue(value);
    return duration > 0 ? duration / 1_000_000 : 0;
}

const OMISSION_KINDS = ['string', 'array', 'object', 'binary'] as const;

function normalizeOmission(value: unknown): LogContentOmission | null {
    const record = asRecord(value);
    if (!record) return null;
    const kind = stringValue(record.kind);
    const path = record.path;
    if (typeof path !== 'string') return null;
    if (!(OMISSION_KINDS as readonly string[]).includes(kind)) return null;
    return {
        path,
        kind: kind as LogContentOmission['kind'],
        original_bytes: record.original_bytes == null ? undefined : numberValue(record.original_bytes),
        stored_bytes: record.stored_bytes == null ? undefined : numberValue(record.stored_bytes),
        original_items: record.original_items == null ? undefined : numberValue(record.original_items),
        stored_items: record.stored_items == null ? undefined : numberValue(record.stored_items),
    };
}

/** 响应正文保存元数据；缺字段的旧记录返回 undefined，避免假造原始大小。 */
function normalizeContentPreview(value: unknown): LogContentPreview | undefined {
    const record = asRecord(value);
    if (!record) return undefined;
    const format = stringValue(record.format);
    if (format !== 'json' && format !== 'text') return undefined;
    const reason = stringValue(record.reason);
    const omissions = Array.isArray(record.omissions)
        ? record.omissions.map(normalizeOmission).filter((item): item is LogContentOmission => item !== null)
        : [];
    return {
        original_bytes: numberValue(record.original_bytes),
        stored_bytes: numberValue(record.stored_bytes),
        format,
        reason: reason === 'size_limit' || reason === 'invalid_utf8' ? reason : undefined,
        omissions: omissions.length > 0 ? omissions : undefined,
        omitted_details: record.omitted_details == null ? undefined : numberValue(record.omitted_details),
    };
}

function normalizeExtensionDecision(value: unknown): AttemptExtensionDecision | undefined {
    const record = asRecord(value);
    if (!record) return undefined;
    const extension_id = stringValue(record.extension_id);
    const action = stringValue(record.action);
    if (!extension_id || !action) return undefined;
    const fieldsRaw = asRecord(record.fields);
    return {
        extension_id,
        extension_version: stringValue(record.extension_version) || undefined,
        binding_id: record.binding_id == null ? undefined : numberValue(record.binding_id),
        hook: stringValue(record.hook) || undefined,
        action,
        reason: stringValue(record.reason) || undefined,
        mode: stringValue(record.mode) || undefined,
        algorithm_version: stringValue(record.algorithm_version) || undefined,
        fields: fieldsRaw ?? undefined,
    };
}

function normalizeAttempt(value: unknown, index: number, durationIsNanoseconds: boolean): ChannelAttempt {
    const record = asRecord(value) ?? {};
    const rawStatus = stringValue(record.status);
    const status: AttemptStatus = rawStatus === 'running'
        || rawStatus === 'success'
        || rawStatus === 'failed'
        || rawStatus === 'canceled'
        || rawStatus === 'circuit_break'
        || rawStatus === 'skipped'
        ? rawStatus
        : record.error ? 'failed' : 'success';
    const duration = durationIsNanoseconds
        ? durationNanosecondsToMilliseconds(record.duration)
        : numberValue(record.duration);
    return {
        channel_id: numberValue(record.channel_id),
        channel_key_id: record.channel_key_id == null ? undefined : numberValue(record.channel_key_id),
        channel_key_remark: stringValue(record.channel_key_remark) || undefined,
        channel_name: stringValue(record.channel_name, '—'),
        model_name: stringValue(record.model_name),
        rate_multiplier: numberValue(record.rate_multiplier),
        attempt_num: numberValue(record.attempt_num, numberValue(record.attempt_index, index + 1)),
        attempt_index: numberValue(record.attempt_index, numberValue(record.attempt_num, index + 1)),
        status,
        duration,
        started_at_ms: record.started_at_ms == null ? undefined : numberValue(record.started_at_ms),
        sticky: record.sticky == null ? undefined : boolValue(record.sticky),
        msg: stringValue(record.msg ?? record.error),
        upstream_status_code: numberValue(record.upstream_status_code) || undefined,
        extension_decision: normalizeExtensionDecision(record.extension_decision),
    };
}

/** 将新概览或旧列表记录统一为当前日志卡片使用的结构。 */
export function normalizeRelayLog(value: RelayLog | RelayLogOverview | unknown): RelayLog {
    const record = asRecord(value) ?? {};
    if ('request_model' in record || 'started_at' in record || 'state' in record) {
        const hasHistory = Array.isArray(record.history);
        const rawAttempts = hasHistory
            ? record.history as unknown[]
            : Array.isArray(record.attempts) ? record.attempts : [];
        const startedAt = timestampSeconds(record.started_at ?? record.time);
        const state = stringValue(record.state, 'success') as RequestState;
        const requestModel = stringValue(record.request_model ?? record.request_model_name);
        const actualModel = stringValue(record.actual_model ?? record.actual_model_name, requestModel);
        const cacheRead = numberValue(record.cache_read_tokens ?? record.cached_tokens);
        const duration = durationNanosecondsToMilliseconds(record.duration);
        const attempts = normalizeAttemptsForLogState(rawAttempts.map((attempt, index) => normalizeAttempt(attempt, index, false)), state) ?? [];
        const finalAttempt = attempts[attempts.length - 1];
        const finalChannel = stringValue(record.final_channel_name ?? record.channel_name, finalAttempt?.channel_name ?? '—');
        const finalRate = numberValue(record.final_rate_multiplier ?? record.rate_multiplier ?? finalAttempt?.rate_multiplier);
        return {
            id: numberValue(record.id),
            time: startedAt,
            request_model_name: requestModel,
            reasoning_effort: stringValue(record.reasoning_effort),
            request_api_key_name: stringValue(record.request_api_key_name ?? record.api_key_name) || undefined,
            channel: numberValue(record.channel ?? finalAttempt?.channel_id),
            channel_name: finalChannel,
            rate_multiplier: finalRate,
            actual_model_name: actualModel,
            upstream_model_name: stringValue(record.upstream_model_name),
            response_model_name: stringValue(record.response_model_name),
            upstream_status_code: numberValue(record.upstream_status_code) || undefined,
            input_tokens: numberValue(record.input_tokens),
            output_tokens: numberValue(record.output_tokens),
            cached_tokens: cacheRead,
            cache_read_tokens: cacheRead,
            cache_write_tokens: numberValue(record.cache_write_tokens),
            ftut: numberValue(record.ftut ?? record.first_token_time),
            use_time: duration,
            duration_observed_at_ms: state === 'running' || state === 'committed' ? performance.now() : undefined,
            cost: numberValue(record.total_cost ?? record.cost),
            debug_enabled: boolValue(record.debug_enabled),
            request_content: stringValue(record.request_content ?? record.request_body),
            response_content: stringValue(record.response_content ?? record.response_body),
            response_content_preview: normalizeContentPreview(record.response_content_preview),
            request_content_truncated: boolValue(record.request_content_truncated),
            response_content_truncated: boolValue(record.response_content_truncated),
            error: stringValue(record.error),
            attempts,
            total_attempts: numberValue(record.total_attempts, attempts.length),
            state,
            started_at: stringValue(record.started_at),
            completed_at: stringValue(record.completed_at),
            client_protocol: stringValue(record.client_protocol),
            stream: typeof record.stream === 'boolean' ? record.stream : undefined,
            final_channel_name: finalChannel,
            final_rate_multiplier: finalRate,
            is_overview: true,
        };
    }

    const old = record as unknown as RelayLog;
    const state = old.state ?? (old.error ? 'failed' : 'success');
    const attempts = normalizeAttemptsForLogState(
        Array.isArray(old.attempts)
            ? old.attempts.map((attempt, index) => normalizeAttempt(attempt, index, false))
            : undefined,
        state,
    );
    return {
        ...old,
        reasoning_effort: stringValue(record.reasoning_effort),
        upstream_status_code: numberValue(record.upstream_status_code) || undefined,
        response_content_preview: normalizeContentPreview(record.response_content_preview),
        attempts,
    };
}

/**
 * 尝试状态
 */
export type AttemptStatus = 'running' | 'success' | 'failed' | 'canceled' | 'circuit_break' | 'skipped';

/**
 * 扩展对单次候选决策的结构化摘要（仅标量字段）。
 */
export interface AttemptExtensionDecision {
    extension_id: string;
    extension_version?: string;
    binding_id?: number;
    hook?: string;
    action: string;
    reason?: string;
    mode?: string;
    algorithm_version?: string;
    fields?: Record<string, unknown>;
}

/**
 * 单次渠道尝试信息
 */
export interface ChannelAttempt {
    channel_id: number;
    channel_key_id?: number;
    channel_key_remark?: string;
    channel_name: string;
    model_name: string;
    rate_multiplier: number; // 当时使用的渠道倍率
    attempt_num: number;    // 第几次尝试
    attempt_index?: number; // 新详情流使用的尝试序号
    status: AttemptStatus;
    duration: number;       // 耗时(毫秒)
    started_at_ms?: number; // 服务端尝试开始时刻(Unix 毫秒)；跳过条目缺失
    sticky?: boolean;
    msg?: string;
    upstream_status_code?: number;
    extension_decision?: AttemptExtensionDecision;
}
function terminalAttemptStatus(state: RequestState): AttemptStatus | undefined {
    switch (state) {
        case 'success': return 'success';
        case 'failed': return 'failed';
        case 'canceled': return 'canceled';
        default: return undefined;
    }
}

function normalizeAttemptsForLogState(attempts: ChannelAttempt[] | undefined, state: RequestState): ChannelAttempt[] | undefined {
    const terminalStatus = terminalAttemptStatus(state);
    if (!terminalStatus || !attempts?.some((attempt) => attempt.status === 'running')) return attempts;
    return attempts.map((attempt) => attempt.status === 'running' ? { ...attempt, status: terminalStatus } : attempt);
}

/**
 * 日志数据
 */
export interface RelayLog {
    debug_enabled?: boolean;
    id: number;
    time: number;                // 时间戳
    request_model_name: string;  // 请求模型名称
    reasoning_effort: string;    // 请求推理强度
    request_api_key_name?: string; // 请求使用的 API Key 名称
    channel: number;             // 实际使用的渠道ID
    channel_name: string;        // 渠道名称
    rate_multiplier: number;     // 当时使用的渠道倍率
    actual_model_name: string;   // 实际使用模型名称
    upstream_model_name?: string;
    response_model_name?: string;
    upstream_status_code?: number;
    input_tokens: number;        // 输入Token
    output_tokens: number;       // 输出Token
    cached_tokens?: number;      // 缓存读取 Token；历史日志可能未采集
    cache_read_tokens?: number;
    cache_write_tokens?: number;
    ftut: number;                // 首字时间(毫秒)
    use_time: number;            // 总用时(毫秒)
    duration_observed_at_ms?: number; // 活动快照的客户端单调观察时刻（毫秒）
    cost: number;                // 消耗费用
    request_content: string;     // 请求内容
    response_content: string;    // 响应内容
    response_content_preview?: LogContentPreview; // 响应正文保存大小与损失元数据
    request_content_truncated: boolean;  // 请求内容是否被截断
    response_content_truncated: boolean; // 响应内容是否被截断
    error: string;               // 错误信息
    attempts?: ChannelAttempt[]; // 所有尝试记录
    total_attempts?: number;     // 总尝试次数
    state?: RequestState;
    started_at?: string;
    completed_at?: string;
    client_protocol?: string;
    stream?: boolean;
    final_channel_name?: string;
    final_rate_multiplier?: number;
    is_overview?: boolean;
}
function getEffectiveLogState(log: RelayLog): RequestState {
    return log.state ?? (log.error ? 'failed' : 'success');
}

function isTerminalLogState(state: RequestState): boolean {
    return state === 'success' || state === 'failed' || state === 'canceled';
}

function mergeRelayLog(existing: RelayLog, incoming: RelayLog): RelayLog {
    const existingState = getEffectiveLogState(existing);
    const incomingState = getEffectiveLogState(incoming);
    const existingTerminal = isTerminalLogState(existingState);
    const incomingTerminal = isTerminalLogState(incomingState);

    // 终态是同一请求的权威结果；断线补拉或旧分页返回的运行中快照不能覆盖它。
    if (existingTerminal && !incomingTerminal) return existing;
    if (!existingTerminal && incomingTerminal) return incoming;
    if (existingTerminal && incomingTerminal) {
        if (existingState === 'success' && incomingState !== 'success') return existing;
        if (incomingState === 'success' && existingState !== 'success') return incoming;
    }

    // 活动快照投影到同一单调观察时刻，避免旧分页与实时流合并后倒退或重复计时。
    if (!existingTerminal && !incomingTerminal
        && existing.duration_observed_at_ms !== undefined
        && incoming.duration_observed_at_ms !== undefined) {
        const observedAt = Math.max(existing.duration_observed_at_ms, incoming.duration_observed_at_ms);
        const elapsed = Math.max(
            existing.use_time + observedAt - existing.duration_observed_at_ms,
            incoming.use_time + observedAt - incoming.duration_observed_at_ms,
        );
        return { ...incoming, use_time: elapsed, duration_observed_at_ms: observedAt };
    }

    // 同一生命周期内以后收到的快照包含更完整的尝试历史和当前渠道。
    return incoming;
}

function normalizeMergedLog(log: RelayLog): RelayLog {
    const state = getEffectiveLogState(log);
    const attempts = normalizeAttemptsForLogState(log.attempts, state);
    if (!attempts || attempts.length === 0) return log;

    const currentAttempt = attempts.find((attempt) => attempt.status === 'running');
    const finalAttempt = [...attempts].reverse().find((attempt) => attempt.status === 'success') ?? attempts[attempts.length - 1];
    const displayedAttempt = currentAttempt ?? finalAttempt;
    return {
        ...log,
        attempts,
        channel: displayedAttempt?.channel_id ?? log.channel,
        channel_name: displayedAttempt?.channel_name ?? log.channel_name,
        rate_multiplier: displayedAttempt?.rate_multiplier ?? log.rate_multiplier,
        actual_model_name: displayedAttempt?.model_name || log.actual_model_name,
        final_channel_name: finalAttempt?.channel_name ?? log.final_channel_name,
        final_rate_multiplier: finalAttempt?.rate_multiplier ?? log.final_rate_multiplier,
    };
}

// 与后端完成记录的数量上限一致；活动请求独立保留，避免被历史窗口挤掉。
const maxCompletedLogs = 100;

function mergeRelayLogList(logs: RelayLog[]): RelayLog[] {
    const byID = new Map<number, RelayLog>();
    for (const log of logs) {
        const existing = byID.get(log.id);
        byID.set(log.id, existing ? mergeRelayLog(existing, log) : log);
    }
    let completedCount = 0;
    return Array.from(byID.values())
        .sort((a, b) => b.time - a.time || b.id - a.id)
        .filter((log) => !isTerminalLogState(getEffectiveLogState(log)) || ++completedCount <= maxCompletedLogs)
        .map(normalizeMergedLog);
}


/**
 * 日志列表查询参数
 */
export interface LogListParams {
    page?: number;
    page_size?: number;
    start_time?: number;
    end_time?: number;
}

/**
 * 进行中请求数据
 */
export interface ActiveRelayRequest {
    id: number;                    // Snowflake ID，与完成后的日志 ID 一致
    time: number;                  // 开始时间戳（秒）
    request_model_name: string;    // 请求模型名称
    request_api_key_name?: string; // 请求使用的 API Key 名称
    channel_name?: string;         // 当前尝试的渠道名称
    actual_model_name?: string;    // 当前尝试的实际上游模型名称
}

/**
 * 清空日志 Hook
 * 
 * @example
 * const clearLogs = useClearLogs();
 * 
 * clearLogs.mutate();
 */
export function useClearLogs() {
    const queryClient = useQueryClient();

    return useMutation({
        mutationFn: async () => {
            return apiRequest<null>('/api/v1/log/clear', { method: 'DELETE' });
        },
        onSuccess: () => {
            logger.log('日志清空成功');
            queryClient.invalidateQueries({ queryKey: ['logs'] });
        },
        onError: (error) => {
            logger.error('日志清空失败:', error);
        },
    });
}

/** 中止指定请求当前正在执行的渠道尝试。 */
export function useStopAttempt() {
    return useMutation({
        mutationFn: ({ requestId, attemptIndex }: { requestId: number; attemptIndex: number }) =>
            apiRequest<null>(`/api/v1/log/${requestId}/${attemptIndex}/stop`, { method: 'POST' }),
    });
}

/** 图片 src 已按部署目录解析；同源携带 Cookie，远程不携带应用凭据或 Referer。 */
export async function fetchLogImage(src: string): Promise<Blob> {
    const response = await fetch(src, { credentials: 'same-origin', referrerPolicy: 'no-referrer' });
    if (!response.ok) throw new ApiError(response.status, response.statusText);
    return response.blob();
}

export interface LogResponseImage {
    src: string;
}

export interface RelayLogBody {
    content?: string;
    truncated?: boolean;
    preview?: LogContentPreview;
    images?: LogResponseImage[];
}

function normalizeLogBody(value: unknown): RelayLogBody {
    if (typeof value === 'string') return { content: value, images: [] };
    const record = asRecord(value) ?? {};
    const content = record.content ?? record.body;
    const images: LogResponseImage[] = [];
    if (Array.isArray(record.images)) {
        for (const image of record.images) {
            const item = asRecord(image);
            if (item && typeof item.src === 'string' && item.src.length > 0) {
                // 后端本地缓存以鉴权 API 路径交付，按部署目录解析；远程 http(s) 与 data URL 原样保留。
                images.push({ src: item.src.startsWith('/api/v1/log/') ? resolveAppURL(item.src) : item.src });
            }
        }
    }
    return {
        content: content == null ? undefined : String(content),
        truncated: record.truncated === true,
        preview: normalizeContentPreview(record.preview),
        images,
    };
}

/** 在打开详情时按需获取请求正文。 */
export function useLogRequestBody(id: number, startedAt: string | undefined, enabled: boolean) {
    return useQuery({
        queryKey: ['logs', id, startedAt ?? '', 'request-body'],
        queryFn: async () => normalizeLogBody(await apiRequest<unknown>(`/api/v1/log/${id}/request-body`)),
        enabled,
        staleTime: Infinity,
    });
}

/** 在打开详情时按需获取最终响应正文。 */
export function useLogResponseBody(id: number, startedAt: string | undefined, enabled: boolean) {
    return useQuery({
        queryKey: ['logs', id, startedAt ?? '', 'response-body'],
        queryFn: async () => normalizeLogBody(await apiRequest<unknown>(`/api/v1/log/${id}/response-body`)),
        enabled,
        staleTime: Infinity,
    });
}

export interface RelayLogDebugHeader {
    name: string;
    value: string;
}

export interface RelayLogDebugBody {
    content: string;
    encoding: 'utf-8' | 'base64';
    truncated: boolean;
    complete: boolean;
    captured_bytes: number;
    stored_bytes: number;
    headers?: RelayLogDebugHeader[];
    headers_truncated?: boolean;
}

export function useLogDebugBody(id: number, startedAt: string | undefined, attemptIndex: number, kind: 'request' | 'response', running: boolean, enabled: boolean) {
    return useQuery({
        queryKey: ['logs', id, startedAt ?? '', 'debug-body', attemptIndex, kind, running],
        queryFn: () => apiRequest<RelayLogDebugBody>(`/api/v1/log/${id}/${attemptIndex}/debug-body?kind=${kind}`),
        enabled,
        refetchInterval: enabled && running && kind === 'response' ? 2000 : false,
        staleTime: running && kind === 'response' ? 0 : Infinity,
        gcTime: 0,
        retry: false,
    });
}

function attemptFromDetail(value: unknown, index = 0): ChannelAttempt {
    const envelope = asRecord(value) ?? {};
    const record = asRecord(envelope.attempt) ?? envelope;
    return normalizeAttempt({
        ...record,
        attempt_num: record.attempt_num ?? record.attempt_index,
    }, index, false);
}

function detailAttemptsFromPayload(value: unknown): ChannelAttempt[] {
    const record = asRecord(value);
    const candidates = record && (Array.isArray(record.history) ? record.history : record.attempts);
    if (!Array.isArray(candidates)) return [];
    const attempts = candidates.map((attempt, index) => attemptFromDetail(attempt, index));
    return normalizeAttemptsForLogState(attempts, stringValue(record?.state) as RequestState) ?? [];
}

function detailPayload(value: unknown): Record<string, unknown> {
    const record = asRecord(value);
    const nested = record?.data;
    return asRecord(nested) ?? record ?? {};
}

/** 为日志详情弹窗订阅尝试历史，兼容运行中和已完成记录。 */
export function useLogDetailStream(id: number, state: RequestState | undefined, enabled: boolean) {
    const [attempts, setAttempts] = useState<ChannelAttempt[]>([]);
    const [runningAttempt, setRunningAttempt] = useState<ChannelAttempt | null>(null);
    const [isCommitted, setIsCommitted] = useState(state === 'committed' || state === 'success');
    const [isConnected, setIsConnected] = useState(false);
    const [error, setError] = useState<Error | null>(null);

    useEffect(() => {
        let cancelled = false;
        let source: EventSource | null = null;
        let reconnectTimer: ReturnType<typeof setTimeout> | null = null;
        let reconnectAttempt = 0;


        const terminal = state === 'success' || state === 'failed' || state === 'canceled';
        if (!enabled || terminal) {
            return () => {
                cancelled = true;
            };
        }

        const closeSource = () => {
            if (!source) return;
            source.onopen = null;
            source.onerror = null;
            source.onmessage = null;
            source.close();
            source = null;
        };

        const scheduleReconnect = () => {
            if (cancelled || reconnectTimer !== null) return;
            const delay = Math.min(1000 * 2 ** reconnectAttempt, 30_000);
            reconnectAttempt += 1;
            reconnectTimer = setTimeout(() => {
                reconnectTimer = null;
                void connect();
            }, delay);
        };

        const applyAttempt = (value: unknown, eventType: 'started' | 'finished') => {
            const parsed = attemptFromDetail(value);
            const next: ChannelAttempt = eventType === 'started' ? { ...parsed, status: 'running' } : parsed;
            setAttempts((current) => {
                const index = current.findIndex((attempt) => (
                    (attempt.attempt_index ?? attempt.attempt_num) === (next.attempt_index ?? next.attempt_num)
                ));
                if (index < 0) return [...current, next].sort((a, b) => (a.attempt_index ?? a.attempt_num) - (b.attempt_index ?? b.attempt_num));
                const updated = [...current];
                updated[index] = { ...updated[index], ...next };
                return updated;
            });
            if (eventType === 'started' || next.status === 'running') {
                setRunningAttempt(next);
            } else {
                setRunningAttempt((current) => (
                    current && (current.attempt_index ?? current.attempt_num) === (next.attempt_index ?? next.attempt_num)
                        ? null
                        : current
                ));
            }
        };

        const applySnapshot = (value: unknown) => {
            const payload = detailPayload(value);
            const snapshotState = stringValue(payload.state) as RequestState;
            const history = detailAttemptsFromPayload(payload);
            if (history.length) setAttempts(history);
            const currentAttempt = payload.current_attempt;
            const currentIndex = numberValue(payload.current_attempt_index, -1);
            if (isTerminalLogState(snapshotState)) {
                setRunningAttempt(null);
            } else if (currentAttempt) {
                setRunningAttempt(attemptFromDetail(currentAttempt));
            } else if (currentIndex >= 0) {
                setRunningAttempt(history.find((attempt) => (attempt.attempt_index ?? attempt.attempt_num) === currentIndex) ?? null);
            }
            if (snapshotState === 'committed' || snapshotState === 'success') setIsCommitted(true);
        };

        const connect = async () => {
            if (cancelled || !enabled) return;
            try {
                source = new EventSource(resolveAppURL(`/api/v1/log/${id}/stream`), { withCredentials: true });
                source.onopen = () => {
                    if (cancelled) return;
                    reconnectAttempt = 0;
                    setIsConnected(true);
                    setError(null);
                };
                source.onmessage = (event) => {
                    try {
                        applySnapshot(JSON.parse(event.data));
                    } catch (cause) {
                        logger.error('解析日志详情快照失败:', cause);
                    }
                };
                source.addEventListener('log', (event) => {
                    try {
                        applySnapshot(JSON.parse((event as MessageEvent<string>).data));
                    } catch (cause) {
                        logger.error('解析日志详情快照失败:', cause);
                    }
                });
                source.addEventListener('attempt.started', (event) => {
                    try {
                        applyAttempt(JSON.parse((event as MessageEvent<string>).data), 'started');
                    } catch (cause) {
                        logger.error('解析日志尝试失败:', cause);
                    }
                });
                source.addEventListener('attempt.finished', (event) => {
                    try {
                        applyAttempt(JSON.parse((event as MessageEvent<string>).data), 'finished');
                    } catch (cause) {
                        logger.error('解析日志尝试失败:', cause);
                    }
                });
                source.addEventListener('response.committed', (event) => {
                    setRunningAttempt(null);
                    setIsCommitted(true);
                    if ((event as MessageEvent<string>).data) {
                        try {
                            applySnapshot(JSON.parse((event as MessageEvent<string>).data));
                        } catch {
                            // response.committed 可能没有 data。
                        }
                    }
                });
                source.onerror = () => {
                    if (cancelled) return;
                    setIsConnected(false);
                    setError(new Error('日志详情流已断开'));
                    closeSource();
                    scheduleReconnect();
                };
            } catch (cause) {
                if (cancelled) return;
                setIsConnected(false);
                setError(cause instanceof Error ? cause : new Error('创建日志详情流失败'));
                scheduleReconnect();
            }
        };

        if (enabled) void connect();
        return () => {
            cancelled = true;
            if (reconnectTimer !== null) clearTimeout(reconnectTimer);
            closeSource();
        };
    }, [enabled, id, state]);

    return { attempts, runningAttempt, isCommitted, isConnected, error };
}

const logsInfiniteQueryKey = (pageSize: number) => ['logs', 'infinite', pageSize] as const;

function activeRequestToRelayLog(req: ActiveRelayRequest): RelayLog {
    const elapsedMs = Math.max(0, Date.now() - req.time * 1000);
    return normalizeRelayLog({
        id: req.id,
        time: req.time,
        request_model: req.request_model_name,
        actual_model: req.actual_model_name ?? req.request_model_name,
        channel_name: req.channel_name ?? '—',
        final_channel_name: req.channel_name ?? '—',
        request_api_key_name: req.request_api_key_name,
        state: 'running',
        duration: elapsedMs * 1_000_000,
    });
}

export type LogStreamStatus = 'connecting' | 'connected' | 'reconnecting' | 'fallback';

/**
 * 主页专用的轻量实时概览 Hook：订阅 /api/v1/log/overview/stream，
 * 每次连通补齐完整 /active 与第一页 /list；不可用时每 10 秒轮询，不打开重复全量流或无限分页缓存。
 */
export function useLogOverview(options: { enabled?: boolean } = {}) {
    const { enabled = true } = options;
    const [logs, setLogs] = useState<RelayLog[]>([]);
    const [status, setStatus] = useState<LogStreamStatus>('connecting');
    const [error, setError] = useState<Error | null>(null);
    const refreshRef = useRef<(() => Promise<void>) | null>(null);

    useEffect(() => {
        if (!enabled) return;

        let cancelled = false;
        let source: EventSource | null = null;
        let retryTimer: ReturnType<typeof setTimeout> | null = null;
        let fallbackTimer: ReturnType<typeof setInterval> | null = null;
        let retryAttempt = 0;
        let opened = false;
        let snapshotInFlight: Promise<void> | null = null;
        let snapshotEvents = new Map<number, RelayLog>();
        let hiddenAt = document.visibilityState === 'hidden' ? Date.now() : null;

        const closeSource = () => {
            if (!source) return;
            source.onopen = null;
            source.onerror = null;
            source.onmessage = null;
            source.close();
            source = null;
        };

        const stopFallbackPolling = () => {
            if (fallbackTimer !== null) {
                clearInterval(fallbackTimer);
                fallbackTimer = null;
            }
        };

        const fetchSnapshot = (): Promise<void> => {
            if (cancelled) return Promise.resolve();
            if (snapshotInFlight) return snapshotInFlight;
            snapshotEvents = new Map();
            snapshotInFlight = (async () => {
                try {
                    const params = new URLSearchParams({ page: '1', page_size: '20' });
                    const [activeRes, listRes] = await Promise.allSettled([
                        apiRequest<ActiveRelayRequest[] | null>('/api/v1/log/active'),
                        apiRequest<unknown[] | null>('/api/v1/log/list?' + params.toString()),
                    ]);
                    if (cancelled) return;

                    const activeItems = activeRes.status === 'fulfilled'
                        ? (activeRes.value ?? []).map(activeRequestToRelayLog)
                        : [];
                    const listItems = listRes.status === 'fulfilled'
                        ? (listRes.value ?? []).map(normalizeRelayLog)
                        : [];
                    const activeIDs = new Set(activeItems.map((item) => item.id));
                    const receivedEvents = Array.from(snapshotEvents.values());

                    if (activeRes.status === 'fulfilled' || listRes.status === 'fulfilled') {
                        setLogs((current) => mergeRelayLogList([
                            ...activeItems,
                            ...listItems,
                            // 完整活动快照淘汰漏收终态的旧活动项；已知终态不能被旧 HTTP 数据复活。
                            ...current.filter((item) =>
                                isTerminalLogState(getEffectiveLogState(item))
                                || activeRes.status !== 'fulfilled'
                                || activeIDs.has(item.id),
                            ),
                            // HTTP 发出后到达的实时事件优先，保留新增活动和最新生命周期状态。
                            ...receivedEvents,
                        ]));
                    }
                } catch (cause) {
                    logger.error('获取日志概览快照失败:', cause);
                } finally {
                    snapshotInFlight = null;
                    snapshotEvents = new Map();
                }
            })();
            return snapshotInFlight;
        };

        const startFallbackPolling = () => {
            if (cancelled || fallbackTimer !== null) return;
            void fetchSnapshot();
            fallbackTimer = setInterval(() => {
                if (document.visibilityState === 'hidden') return;
                void fetchSnapshot();
            }, 10_000);
        };

        const applyOverview = (event: MessageEvent<string>) => {
            if (cancelled) return;
            try {
                const parsed = JSON.parse(event.data) as unknown;
                const next = normalizeRelayLog(parsed);
                if (!next.id) return;
                if (snapshotInFlight) {
                    const existing = snapshotEvents.get(next.id);
                    snapshotEvents.set(next.id, existing ? mergeRelayLog(existing, next) : next);
                }
                setLogs((current) => mergeRelayLogList([...current, next]));
            } catch (cause) {
                logger.error('解析日志概览失败:', cause);
            }
        };

        const scheduleReconnect = () => {
            if (cancelled || retryTimer !== null) return;
            if (!opened && retryAttempt >= 3) {
                setStatus('fallback');
                startFallbackPolling();
                return;
            }
            setStatus('reconnecting');
            const delay = Math.min(1000 * 2 ** retryAttempt, 30_000);
            retryAttempt += 1;
            retryTimer = setTimeout(() => {
                retryTimer = null;
                void connect();
            }, delay);
        };

        const connect = () => {
            if (cancelled) return;
            try {
                closeSource();
                const nextSource = new EventSource(resolveAppURL('/api/v1/log/overview/stream'), { withCredentials: true });
                source = nextSource;
                nextSource.onopen = () => {
                    if (cancelled) return;
                    opened = true;
                    retryAttempt = 0;
                    stopFallbackPolling();
                    setStatus('connected');
                    setError(null);
                    // 重连前的补拉可能漏掉断线期间的终态；等旧补拉完成后再取新快照。
                    void (async () => {
                        await snapshotInFlight;
                        if (!cancelled && source === nextSource) {
                            await fetchSnapshot();
                        }
                    })();
                };
                nextSource.onmessage = applyOverview;
                nextSource.addEventListener('log', applyOverview);
                nextSource.onerror = () => {
                    if (cancelled) return;
                    closeSource();
                    setError(new Error('日志概览流已断开'));
                    void fetchSnapshot();
                    scheduleReconnect();
                };
            } catch (cause) {
                if (cancelled) return;
                setError(cause instanceof Error ? cause : new Error('创建日志概览流失败'));
                scheduleReconnect();
            }
        };

        const resumeOverview = () => {
            if (cancelled || document.visibilityState === 'hidden') return;
            const wasHiddenLongEnough = hiddenAt !== null && Date.now() - hiddenAt >= 5_000;
            hiddenAt = null;
            if (!opened && retryAttempt >= 3) {
                void fetchSnapshot();
                return;
            }
            if (source && source.readyState !== EventSource.CLOSED && !wasHiddenLongEnough) return;
            if (retryTimer !== null) {
                clearTimeout(retryTimer);
                retryTimer = null;
            }
            connect();
        };

        const handleVisibilityChange = () => {
            if (document.visibilityState === 'hidden') {
                hiddenAt = Date.now();
            } else {
                resumeOverview();
            }
        };

        refreshRef.current = async () => {
            if (cancelled) return;
            if (retryTimer !== null) {
                clearTimeout(retryTimer);
                retryTimer = null;
            }
            retryAttempt = 0;
            opened = false;
            stopFallbackPolling();
            setStatus('connecting');
            connect();
            await fetchSnapshot();
        };

        connect();
        document.addEventListener('visibilitychange', handleVisibilityChange);
        window.addEventListener('focus', resumeOverview);
        window.addEventListener('online', resumeOverview);
        window.addEventListener('pageshow', resumeOverview);

        return () => {
            cancelled = true;
            refreshRef.current = null;
            if (retryTimer !== null) clearTimeout(retryTimer);
            stopFallbackPolling();
            closeSource();
            document.removeEventListener('visibilitychange', handleVisibilityChange);
            window.removeEventListener('focus', resumeOverview);
            window.removeEventListener('online', resumeOverview);
            window.removeEventListener('pageshow', resumeOverview);
        };
    }, [enabled]);

    const refresh = useCallback(async () => {
        if (refreshRef.current) {
            await refreshRef.current();
        }
    }, []);

    const activeLogs = useMemo(
        () => logs.filter((log) => log.state === 'running' || log.state === 'committed'),
        [logs],
    );

    const recentLogs = useMemo(
        () => logs.filter((log) => log.state !== 'running' && log.state !== 'committed'),
        [logs],
    );

    return {
        logs,
        activeLogs,
        recentLogs,
        isConnected: status === 'connected',
        status,
        error,
        refresh,
    };
}

/**
 * 日志管理 Hook
 * 整合初始加载、SSE 实时推送、滚动加载更多
 * 
 * @example
 * const { logs, isConnected, hasMore, isLoadingMore, loadMore, clear } = useLogs();
 * 
 * // logs 自动包含历史日志和实时日志，按时间倒序
 * logs.forEach(log => console.log(log.request_model_name));
 * 
 * // 滚动到底部时加载更多
 * if (hasMore && !isLoadingMore) loadMore();
 */
export function useLogs(options: { pageSize?: number } = {}) {
    const { pageSize = 20 } = options;

    const [isConnected, setIsConnected] = useState(false);
    const [error, setError] = useState<Error | null>(null);
    const [activeRequests, setActiveRequests] = useState<ActiveRelayRequest[]>([]);
    const [overviewLogs, setOverviewLogs] = useState<RelayLog[]>([]);
    const [overviewUsable, setOverviewUsable] = useState(false);
    const overviewUsableRef = useRef(false);
    const eventSourceRef = useRef<EventSource | null>(null);
    const reconnectAttemptRef = useRef(0);
    const reconnectTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
    const connectGenerationRef = useRef(0);
    const activeEventVersionRef = useRef(0);
    const activeFetchInFlightRef = useRef(false);
    // 后台期间 JS 定时器会被冻结/节流，用标记 + 隐藏时长判断是否必须强制重建连接
    const needsReconnectRef = useRef(false);
    const hiddenAtRef = useRef<number | null>(null);
    const connectingRef = useRef(false);
    const catchUpInFlightRef = useRef(false);
    const overviewSourceRef = useRef<EventSource | null>(null);

    const queryClient = useQueryClient();

    const logsQuery = useInfiniteQuery({
        queryKey: logsInfiniteQueryKey(pageSize),
        initialPageParam: 1,
        queryFn: async ({ pageParam }) => {
            const params = new URLSearchParams();
            params.set('page', String(pageParam));
            params.set('page_size', String(pageSize));
            const result = await apiRequest<unknown[] | null>(`/api/v1/log/list?${params.toString()}`);
            return (result ?? []).map(normalizeRelayLog);
        },
        getNextPageParam: (lastPage, allPages) => {
            if (!lastPage || lastPage.length < pageSize) return undefined;
            return allPages.length + 1;
        },
        staleTime: Infinity,
        // 切回日志页时不重新加载所有历史分页；由初始查询完成后的最新日志补拉同步增量，
        // 避免分页 refetch 的旧响应覆盖 SSE/补拉刚写入的最新日志。
        refetchOnMount: false,
    });

    const fallbackLogs = useMemo(() => {
        return mergeRelayLogList(logsQuery.data?.pages.flat() ?? []);
    }, [logsQuery.data]);
    const mergedLogs = useMemo(() => {
        if (!overviewUsable) return fallbackLogs;
        return mergeRelayLogList([...fallbackLogs, ...overviewLogs]);
    }, [fallbackLogs, overviewLogs, overviewUsable]);

    // 新日志流提供完整的进程内快照和运行中请求更新；连接不可用时继续使用旧分页/日志流。
    useEffect(() => {
        let cancelled = false;
        let source: EventSource | null = null;
        let retryTimer: ReturnType<typeof setTimeout> | null = null;
        let retryAttempt = 0;
        let opened = false;
        let hiddenAt = document.visibilityState === 'hidden' ? Date.now() : null;

        const closeSource = () => {
            if (!source) return;
            source.onopen = null;
            source.onerror = null;
            source.onmessage = null;
            source.close();
            if (overviewSourceRef.current === source) overviewSourceRef.current = null;
            source = null;
        };

        const disableOverview = () => {
            overviewUsableRef.current = false;
            setOverviewUsable(false);
            setOverviewLogs([]);
        };

        const applyOverview = (event: MessageEvent<string>) => {
            try {
                const parsed = JSON.parse(event.data) as unknown;
                const next = normalizeRelayLog(parsed);
                if (!next.id) return;
                setOverviewLogs((current) => mergeRelayLogList([...current, next]));
            } catch (cause) {
                logger.error('解析日志概览失败:', cause);
            }
        };

        const scheduleReconnect = () => {
            if (cancelled || retryTimer !== null) return;
            // 新路由不存在时让旧 /list + /stream 继续工作，不在后台无限制造请求。
            if (!opened && retryAttempt >= 3) return;
            const delay = Math.min(1000 * 2 ** retryAttempt, 30_000);
            retryAttempt += 1;
            retryTimer = setTimeout(() => {
                retryTimer = null;
                void connect();
            }, delay);
        };

        const connect = async () => {
            if (cancelled) return;
            try {
                source = new EventSource(resolveAppURL('/api/v1/log/overview/stream'), { withCredentials: true });
                overviewSourceRef.current = source;
                source.onopen = () => {
                    if (cancelled) return;
                    opened = true;
                    retryAttempt = 0;
                    overviewUsableRef.current = true;
                    setOverviewUsable(true);
                    setIsConnected(true);
                    setError(null);
                };
                source.onmessage = applyOverview;
                source.addEventListener('log', applyOverview);
                source.onerror = () => {
                    if (cancelled) return;
                    disableOverview();
                    closeSource();
                    if (opened) {
                        setIsConnected(false);
                        setError(new Error('日志概览流已断开'));
                    }
                    scheduleReconnect();
                };
            } catch (cause) {
                if (cancelled) return;
                if (opened) {
                    disableOverview();
                    setError(cause instanceof Error ? cause : new Error('创建日志概览流失败'));
                }
                scheduleReconnect();
            }
        };

        const resumeOverview = () => {
            if (cancelled || document.visibilityState === 'hidden') return;
            const wasHiddenLongEnough = hiddenAt !== null && Date.now() - hiddenAt >= 5_000;
            hiddenAt = null;
            if (source && source.readyState !== EventSource.CLOSED && !wasHiddenLongEnough) return;
            if (!opened && retryAttempt >= 3) return;
            if (retryTimer !== null) {
                clearTimeout(retryTimer);
                retryTimer = null;
            }
            // 回前台时重建可能已失效的连接，用服务端快照替换断线期间的活动状态。
            disableOverview();
            closeSource();
            void connect();
        };
        const handleVisibilityChange = () => {
            if (document.visibilityState === 'hidden') {
                hiddenAt = Date.now();
            } else {
                resumeOverview();
            }
        };

        void connect();
        document.addEventListener('visibilitychange', handleVisibilityChange);
        window.addEventListener('focus', resumeOverview);
        window.addEventListener('online', resumeOverview);
        window.addEventListener('pageshow', resumeOverview);
        return () => {
            cancelled = true;
            if (retryTimer !== null) clearTimeout(retryTimer);
            closeSource();
            document.removeEventListener('visibilitychange', handleVisibilityChange);
            window.removeEventListener('focus', resumeOverview);
            window.removeEventListener('online', resumeOverview);
            window.removeEventListener('pageshow', resumeOverview);
        };
    }, []);


    const overviewActiveRequests = useMemo<ActiveRelayRequest[]>(() => {
        return overviewLogs
            .filter((log) => log.state === 'running' || log.state === 'committed')
            .map((log) => {
                const currentAttempt = log.attempts?.find((attempt) => attempt.status === 'running') ?? log.attempts?.[log.attempts.length - 1];
                return {
                    id: log.id,
                    time: log.time,
                    request_model_name: log.request_model_name,
                    request_api_key_name: log.request_api_key_name,
                    channel_name: currentAttempt?.channel_name ?? log.channel_name,
                    actual_model_name: currentAttempt?.model_name ?? log.actual_model_name,
                };
            });
    }, [overviewLogs]);

    const logs = mergedLogs;
    const visibleActiveRequests = overviewUsable ? overviewActiveRequests : activeRequests;
    const loadMore = useCallback(async () => {
        if (!logsQuery.hasNextPage) return;
        if (logsQuery.isFetchingNextPage) return;

        try {
            await logsQuery.fetchNextPage();
        } catch (e) {
            logger.error('加载更多日志失败:', e);
        }
    }, [logsQuery]);

    const prependLogs = useCallback((incoming: RelayLog[]) => {
        if (incoming.length === 0) return;

        queryClient.setQueryData(
            logsInfiniteQueryKey(pageSize),
            (old: InfiniteData<RelayLog[], number> | undefined) => {
                const pages = old?.pages ?? [[]];
                const existingLogs = pages.flat();
                const retained = mergeRelayLogList([...existingLogs, ...incoming]);
                const byID = new Map(retained.map((log) => [log.id, log]));
                const existingIds = new Set(existingLogs.map((log) => log.id));
                const freshLogs = retained.filter((log) => !existingIds.has(log.id));

                // 裁剪缓存本身；分页重叠项留在原页，避免短页被误判为历史结束。
                return {
                    pages: pages.map((page, index) => {
                        const nextPage: RelayLog[] = index === 0 ? [...freshLogs] : [];
                        for (const log of page) {
                            const latest = byID.get(log.id);
                            if (!latest) continue;
                            nextPage.push(latest);
                        }
                        return nextPage;
                    }),
                    pageParams: old?.pageParams ?? [1],
                };
            }
        );
    }, [pageSize, queryClient]);

    const applyActiveEvent = useCallback((event: { type: 'start' | 'update' | 'end'; request?: ActiveRelayRequest; id?: number }) => {
        activeEventVersionRef.current += 1;
        setActiveRequests((prev) => {
            switch (event.type) {
                case 'start':
                    if (!event.request) return prev;
                    if (prev.some((r) => r.id === event.request!.id)) return prev;
                    return [...prev, event.request!];
                case 'update': {
                    if (!event.request) return prev;
                    const exists = prev.some((r) => r.id === event.request!.id);
                    if (!exists) return [...prev, event.request!];
                    return prev.map((r) => (r.id === event.request!.id ? event.request! : r));
                }
                case 'end':
                    if (event.id === undefined) return prev;
                    return prev.filter((r) => r.id !== event.id);
                default:
                    return prev;
            }
        });
    }, []);

    const fetchActive = useCallback(async () => {
        if (activeFetchInFlightRef.current) return;
        activeFetchInFlightRef.current = true;
        const eventVersion = activeEventVersionRef.current;
        try {
            const result = await apiRequest<ActiveRelayRequest[] | null>('/api/v1/log/active');
            if (eventVersion === activeEventVersionRef.current) {
                setActiveRequests(result ?? []);
            }
        } catch (e) {
            logger.error('获取进行中请求失败:', e);
        } finally {
            activeFetchInFlightRef.current = false;
        }
    }, []);

    const catchUpLatestLogs = useCallback(async () => {
        if (catchUpInFlightRef.current) return;
        catchUpInFlightRef.current = true;
        try {
            // 断线期间可能漏推，回前台/重连后补拉最近一页
            const catchUpPageSize = Math.min(100, Math.max(pageSize, 50));
            const params = new URLSearchParams();
            params.set('page', '1');
            params.set('page_size', String(catchUpPageSize));
            const result = await apiRequest<unknown[] | null>(`/api/v1/log/list?${params.toString()}`);
            if (result?.length) {
                prependLogs(result.map(normalizeRelayLog));
            }
        } catch (e) {
            logger.error('补拉最新日志失败:', e);
        } finally {
            catchUpInFlightRef.current = false;
        }
    }, [pageSize, prependLogs]);

    useEffect(() => {
        if (logsQuery.isFetched && !overviewUsable) {
            void catchUpLatestLogs();
        }
    }, [logsQuery.isFetched, overviewUsable, catchUpLatestLogs]);

    useEffect(() => {
        // 概览已经包含活动请求与终态更新；旧流会重复推送含正文的记录。
        if (overviewUsable) return;

        let cancelled = false;
        const maxReconnectDelayMs = 30_000;
        // 后台超过该时长后，即使 readyState 仍是 OPEN 也强制重建（避免僵尸连接）
        const forceReconnectAfterHiddenMs = 5_000;

        const clearReconnectTimer = () => {
            if (reconnectTimerRef.current !== null) {
                clearTimeout(reconnectTimerRef.current);
                reconnectTimerRef.current = null;
            }
        };

        const closeEventSource = () => {
            if (eventSourceRef.current) {
                eventSourceRef.current.onopen = null;
                eventSourceRef.current.onmessage = null;
                eventSourceRef.current.onerror = null;
                eventSourceRef.current.close();
                eventSourceRef.current = null;
            }
            if (!overviewUsableRef.current) setIsConnected(false);
            connectingRef.current = false;
        };

        const scheduleReconnect = () => {
            if (cancelled || reconnectTimerRef.current !== null) return;

            needsReconnectRef.current = true;

            // 后台标签页里定时器不可靠，只记标记，等 visibilitychange 再连
            if (typeof document !== 'undefined' && document.visibilityState === 'hidden') {
                return;
            }

            const attempt = reconnectAttemptRef.current;
            const delayMs = Math.min(1000 * 2 ** attempt, maxReconnectDelayMs);
            reconnectAttemptRef.current = attempt + 1;

            reconnectTimerRef.current = setTimeout(() => {
                reconnectTimerRef.current = null;
                if (typeof document !== 'undefined' && document.visibilityState === 'hidden') {
                    needsReconnectRef.current = true;
                    return;
                }
                void connect();
            }, delayMs);
        };

        const connect = async (options?: { catchUp?: boolean; force?: boolean }) => {
            if (cancelled) return;
            // force 时允许打断卡住的连接过程（长时间后台后 connecting 可能残留）
            if (connectingRef.current && !options?.force) return;

            clearReconnectTimer();
            closeEventSource();

            connectingRef.current = true;
            const generation = ++connectGenerationRef.current;
            const shouldCatchUp =
                Boolean(options?.catchUp)
                || needsReconnectRef.current
                || reconnectAttemptRef.current > 0;

            try {
                if (cancelled || generation !== connectGenerationRef.current) {
                    if (generation === connectGenerationRef.current) {
                        connectingRef.current = false;
                    }
                    return;
                }

                const eventSource = new EventSource(resolveAppURL('/api/v1/log/stream'), { withCredentials: true });
                eventSourceRef.current = eventSource;
                // EventSource 已创建后就释放 connecting 锁；是否连上由 onopen/onerror 处理
                connectingRef.current = false;

                eventSource.onopen = () => {
                    if (cancelled || generation !== connectGenerationRef.current) return;
                    setIsConnected(true);
                    setError(null);
                    reconnectAttemptRef.current = 0;
                    needsReconnectRef.current = false;
                    void fetchActive();
                    if (shouldCatchUp) {
                        void catchUpLatestLogs();
                    }
                };

                eventSource.onmessage = (event) => {
                    try {
                        if (cancelled || overviewUsableRef.current) return;
                        const log = normalizeRelayLog(JSON.parse(event.data));
                        prependLogs([log]);
                        // 请求结束的日志到达时同步移除进行中条目（active_end 事件丢失时的兜底）
                        setActiveRequests((prev) => prev.filter((r) => r.id !== log.id));
                    } catch (e) {
                        logger.error('解析日志数据失败:', e);
                    }
                };

                eventSource.addEventListener('active_start', (event) => {
                    try {
                        const request: ActiveRelayRequest = JSON.parse(event.data);
                        applyActiveEvent({ type: 'start', request });
                    } catch (e) {
                        logger.error('解析进行中请求事件失败:', e);
                    }
                });

                eventSource.addEventListener('active_update', (event) => {
                    try {
                        const request: ActiveRelayRequest = JSON.parse(event.data);
                        applyActiveEvent({ type: 'update', request });
                    } catch (e) {
                        logger.error('解析进行中请求事件失败:', e);
                    }
                });

                eventSource.addEventListener('active_end', (event) => {
                    try {
                        const data: { id?: number } = JSON.parse(event.data);
                        if (typeof data.id === 'number') {
                            applyActiveEvent({ type: 'end', id: data.id });
                        }
                    } catch (e) {
                        logger.error('解析进行中请求事件失败:', e);
                    }
                });

                eventSource.onerror = () => {
                    if (cancelled || generation !== connectGenerationRef.current) return;
                    setIsConnected(false);
                    setError(new Error('SSE 连接断开'));
                    // Reconnect with a fresh EventSource so the browser re-sends the auth cookie.
                    closeEventSource();
                    scheduleReconnect();
                };
            } catch (e) {
                if (cancelled || generation !== connectGenerationRef.current) return;
                connectingRef.current = false;
                setError(e instanceof Error ? e : new Error('创建日志流失败'));
                logger.error('创建日志流失败:', e);
                scheduleReconnect();
            }
        };

        const resumeStream = (reason: string) => {
            if (cancelled) return;
            if (typeof document !== 'undefined' && document.visibilityState === 'hidden') return;

            const readyState = eventSourceRef.current?.readyState;
            const isOpen = readyState === EventSource.OPEN;
            const hiddenForMs =
                hiddenAtRef.current !== null ? Date.now() - hiddenAtRef.current : 0;
            const wasHiddenLongEnough = hiddenForMs >= forceReconnectAfterHiddenMs;
            const shouldForceReconnect =
                !isOpen || needsReconnectRef.current || wasHiddenLongEnough;

            logger.log(`日志 SSE 恢复: ${reason}`, {
                isOpen,
                needsReconnect: needsReconnectRef.current,
                hiddenForMs,
                shouldForceReconnect,
            });

            // 无论 SSE 是否可用，先用列表接口补齐，避免长时间后台后“既不推也不拉”
            void catchUpLatestLogs();
            void fetchActive();

            if (shouldForceReconnect) {
                // 切回前台后立刻重建连接，并补拉断线期间的日志
                reconnectAttemptRef.current = 0;
                clearReconnectTimer();
                needsReconnectRef.current = true;
                void connect({ catchUp: true, force: true });
                return;
            }
        };

        const handleVisibilityChange = () => {
            if (typeof document === 'undefined') return;

            if (document.visibilityState === 'hidden') {
                hiddenAtRef.current = Date.now();
                return;
            }

            resumeStream('visibilitychange');
            hiddenAtRef.current = null;
        };

        const handleFocusOrOnline = () => {
            resumeStream('focus/online');
            hiddenAtRef.current = null;
        };

        void connect();
        const activeSyncTimer = setInterval(() => {
            void fetchActive();
        }, 10_000);

        if (typeof document !== 'undefined') {
            if (document.visibilityState === 'hidden') {
                hiddenAtRef.current = Date.now();
            }
            document.addEventListener('visibilitychange', handleVisibilityChange);
        }
        if (typeof window !== 'undefined') {
            window.addEventListener('online', handleFocusOrOnline);
            window.addEventListener('focus', handleFocusOrOnline);
            window.addEventListener('pageshow', handleFocusOrOnline);
        }

        return () => {
            cancelled = true;
            connectGenerationRef.current += 1;
            clearReconnectTimer();
            closeEventSource();
            needsReconnectRef.current = false;
            hiddenAtRef.current = null;

            if (typeof document !== 'undefined') {
                document.removeEventListener('visibilitychange', handleVisibilityChange);
            }
            if (typeof window !== 'undefined') {
                window.removeEventListener('online', handleFocusOrOnline);
                window.removeEventListener('focus', handleFocusOrOnline);
                window.removeEventListener('pageshow', handleFocusOrOnline);
            }
            clearInterval(activeSyncTimer);
        };
    }, [applyActiveEvent, catchUpLatestLogs, fetchActive, overviewUsable, pageSize, prependLogs]);

    const clear = useCallback(() => {
        queryClient.removeQueries({ queryKey: logsInfiniteQueryKey(pageSize) });
    }, [pageSize, queryClient]);

    return {
        logs,
        activeRequests: visibleActiveRequests,
        isConnected,
        isOverview: overviewUsable,
        error,
        listError: logsQuery.error,
        isError: logsQuery.isError,
        isFetching: logsQuery.isFetching,
        hasMore: !!logsQuery.hasNextPage,
        isLoading: logsQuery.isLoading,
        isLoadingMore: logsQuery.isFetchingNextPage,
        loadMore,
        refetch: logsQuery.refetch,
        clear,
    };
}
