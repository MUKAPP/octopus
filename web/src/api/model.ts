import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { apiRequest } from './client';
import { logger } from '@/lib/logger';

/**
 * LLM 价格信息
 */
export interface LLMPrice {
    input: number;
    output: number;
    cache_read: number;
    cache_write: number;
    price_schedule?: LLMPriceSchedule | null;
}

export interface LLMTimePrice extends Omit<LLMPrice, 'price_schedule'> {
    name: string;
    start: string;
    end: string;
    weekdays?: number[];
    multiplier?: number;
}

export interface LLMPriceSchedule {
    timezone: string;
    excluded_dates?: string[];
    rules: LLMTimePrice[];
}

/**
 * LLM 模型信息
 */
export interface PriceRules {
    exchange?: { code: string; per_usd: number };
    write_5m?: number;
    write_1h?: number;
    channels?: (Rates & { channel_id: number })[];
    tiers?: (Rates & { above: number })[];
}

export interface LLMInfo extends LLMPrice {
    rules?: PriceRules;
    price_source?: 'auto' | 'manual' | 'missing' | 'free';
    active?: LLMPrice;
    preset?: LLMPrice;
    name: string;
}

/**
 * LLM 渠道关联信息
 */
export interface LLMChannel {
    name: string;
    enabled: boolean;
    channel_id: number;
    channel_name: string;
    rate_multiplier: number;
}

/**
 * 获取 LLM 模型列表 Hook
 * 
 * @example
 * const { data: models, isLoading, error } = useModelList();
 * 
 * if (isLoading) return <Loading />;
 * if (error) return <Error message={error.message} />;
 * 
 * models?.forEach(model => console.log(model.name, model.input));
 */
export function useModelList() {
    return useQuery({
        queryKey: ['models', 'list'],
        queryFn: async () => {
            return apiRequest<LLMInfo[]>('/api/v1/model/list');
        },
        refetchInterval: 30000,
        refetchOnMount: 'always',
    });
}

/**
 * 获取 LLM 模型与渠道关联列表 Hook
 * 
 * @example
 * const { data: channelModels, isLoading, error } = useModelChannelList();
 * 
 * if (isLoading) return <Loading />;
 * if (error) return <Error message={error.message} />;
 * 
 * channelModels?.forEach(item => console.log(item.name, item.channel_name));
 */
export function useModelChannelList() {
    return useQuery({
        queryKey: ['models', 'channel'],
        queryFn: async () => {
            return apiRequest<LLMChannel[]>('/api/v1/model/channel');
        },
        refetchInterval: 30000,
    });
}

/**
 * 更新 LLM 模型 Hook
 * 
 * @example
 * const updateModel = useUpdateModel();
 * 
 * updateModel.mutate({
 *   name: 'gpt-4',
 *   input: 0.03,
 *   output: 0.06,
 *   cache_read: 0.015,
 *   cache_write: 0.03,
 * });
 */
export function useUpdateModel() {
    const queryClient = useQueryClient();

    return useMutation({
        mutationFn: async (data: LLMInfo) => {
            return apiRequest<LLMInfo>('/api/v1/model/update', { method: 'POST', body: data });
        },
        onSuccess: (data) => {
            logger.log('模型更新成功:', data);
            queryClient.invalidateQueries({ queryKey: ['models', 'list'] });
        },
        onError: (error) => {
            logger.error('模型更新失败:', error);
        },
    });
}

/**
 * 创建 LLM 模型 Hook
 * 
 * @example
 * const createModel = useCreateModel();
 * 
 * createModel.mutate({
 *   name: 'gpt-4',
 *   input: 0.03,
 *   output: 0.06,
 *   cache_read: 0.015,
 *   cache_write: 0.03,
 * });
 */
export function useCreateModel() {
    const queryClient = useQueryClient();

    return useMutation({
        mutationFn: async (data: LLMInfo) => {
            return apiRequest<LLMInfo>('/api/v1/model/create', { method: 'POST', body: data });
        },
        onSuccess: (data) => {
            logger.log('模型创建成功:', data);
            queryClient.invalidateQueries({ queryKey: ['models', 'list'] });
        },
        onError: (error) => {
            logger.error('模型创建失败:', error);
        },
    });
}

/**
 * 删除 LLM 模型 Hook
 * 
 * @example
 * const deleteModel = useDeleteModel();
 * 
 * deleteModel.mutate('gpt-4'); // 删除名称为 'gpt-4' 的模型
 */
export function useDeleteModel() {
    const queryClient = useQueryClient();

    return useMutation({
        mutationFn: async (name: string) => {
            return apiRequest<null>('/api/v1/model/delete', { method: 'POST', body: { name } });
        },
        onSuccess: () => {
            logger.log('模型删除成功');
            queryClient.invalidateQueries({ queryKey: ['models', 'list'] });
        },
        onError: (error) => {
            logger.error('模型删除失败:', error);
        },
    });
}

/**
 * 更新 LLM 模型价格 Hook
 * 
 * @example
 * const updatePrice = useUpdateModelPrice();
 * 
 * updatePrice.mutate(); // 触发价格更新
 */
export function useUpdateModelPrice() {
    const queryClient = useQueryClient();

    return useMutation({
        mutationFn: async () => {
            return apiRequest<null>('/api/v1/model/update-price', { method: 'POST', body: {} });
        },
        onSuccess: () => {
            logger.log('模型价格更新成功');
            queryClient.invalidateQueries({ queryKey: ['models', 'sync-report'] });
            queryClient.invalidateQueries({ queryKey: ['models', 'list'] });
            queryClient.invalidateQueries({ queryKey: ['models', 'last-update-time'] });
        },
        onError: (error) => {
            logger.error('模型价格更新失败:', error);
        },
    });
}

/**
 * 获取 LLM 模型价格最后更新时间 Hook
 * 
 * @example
 * const { data: lastUpdateTime } = useLastUpdateTime();
 * 
 * if (lastUpdateTime) {
 *   console.log('最后更新:', new Date(lastUpdateTime).toLocaleString());
 * }
 */
export function useLastUpdateTime() {
    return useQuery({
        queryKey: ['models', 'last-update-time'],
        queryFn: async () => {
            return apiRequest<string>('/api/v1/model/last-update-time');
        },
        refetchInterval: 30000,
    });
}

export const rateKeys = ['input', 'output', 'cache_read', 'cache_write'] as const;
export type RateKey = typeof rateKeys[number];
export type Rates = Record<RateKey, number>;
export interface PriceChange { name: string; before: LLMInfo; after: LLMInfo }

export function usePriceBatch() {
    const client = useQueryClient();
    return useMutation({
        mutationFn: ({ changes, cleanup }: { changes: PriceChange[]; cleanup: boolean }) =>
            apiRequest<number>('/api/v1/model/batch', { method: 'POST', params: { cleanup }, body: changes }),
        onSuccess: () => client.invalidateQueries({ queryKey: ['models', 'list'] }),
    });
}

export function useEstimate() {
    return useMutation({
        mutationFn: (body: { model: LLMInfo; at: string; usage: Rates & { channel_id: number; write_5m: number; write_1h: number } }) =>
            apiRequest<{ rule: number; channel_id: number; above: number; cost: Rates; base: Rates; source: string }>('/api/v1/model/estimate', { method: 'POST', body }),
    });
}

export function useSyncReport() {
    return useQuery({
        queryKey: ['models', 'sync-report'], refetchInterval: 30000,
        queryFn: () => apiRequest<{ at: string; fetched: number; skipped: number; missing: number; changes: {name: string; before: Rates; after: Rates}[] | null }>('/api/v1/model/sync-report'),
    });
}