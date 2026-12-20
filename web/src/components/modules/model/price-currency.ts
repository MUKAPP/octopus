import type { LLMInfo, Rates } from '@/api/model';

// Only monetary fields change units. Never scale thresholds, IDs or multipliers.
export function scaleRates<T extends Rates>(row: T, factor: number): T {
    return {
        ...row,
        input: row.input * factor,
        output: row.output * factor,
        cache_read: row.cache_read * factor,
        cache_write: row.cache_write * factor,
    };
}

export function convertPrices(model: LLMInfo, factor: number): LLMInfo {
    if (factor === 1) return model;
    const { rules, price_schedule } = model;
    return {
        ...scaleRates(model, factor),
        price_schedule: price_schedule && {
            ...price_schedule, rules: price_schedule.rules.map(r => scaleRates(r, factor)),
        },
        rules: rules && {
            ...rules,
            tiers: rules.tiers?.map(r => scaleRates(r, factor)),
            channels: rules.channels?.map(r => scaleRates(r, factor)),
            write_5m: rules.write_5m === undefined ? undefined : rules.write_5m * factor,
            write_1h: rules.write_1h === undefined ? undefined : rules.write_1h * factor,
        },
    };
}
