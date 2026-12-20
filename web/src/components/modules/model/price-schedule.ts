import type { LLMPriceSchedule, LLMTimePrice } from '@/api/model';

type Amount = 'input' | 'output' | 'cache_read' | 'cache_write';
export type RuleDraft = Omit<LLMTimePrice, Amount | 'multiplier'> & Record<Amount, number | ''> & { multiplier?: number | '' };

export interface PriceScheduleDraft {
    timezone: string;
    excludedDates: string;
    rules: RuleDraft[];
}

export function toScheduleDraft(schedule?: LLMPriceSchedule | null): PriceScheduleDraft | null {
    return schedule ? {
        timezone: schedule.timezone,
        excludedDates: schedule.excluded_dates?.join(', ') ?? '',
        rules: schedule.rules.map(rule => ({ ...rule, weekdays: rule.weekdays ? [...rule.weekdays] : [] })),
    } : null;
}

export function fromScheduleDraft(draft: PriceScheduleDraft | null): LLMPriceSchedule | null {
    return draft ? {
        timezone: draft.timezone.trim(),
        excluded_dates: draft.excludedDates.split(/[,，\s]+/).filter(Boolean),
        rules: draft.rules.map(rule => ({
            ...rule, input: Number(rule.input), output: Number(rule.output),
            cache_read: Number(rule.cache_read), cache_write: Number(rule.cache_write),
            multiplier: rule.multiplier === undefined ? undefined : Number(rule.multiplier),
        })),
    } : null;
}

export const week = [1, 2, 3, 4, 5, 6, 0];
const minutes = (time: string) => {
    if (!/^(?:[01]\d|2[0-3]):[0-5]\d$|^24:00$/.test(time)) return NaN;
    return Number(time.slice(0, 2)) * 60 + Number(time.slice(3));
};
export const clock = (minute: number) => [Math.floor(minute / 60), minute % 60].map(n => String(n).padStart(2, '0')).join(':');

// Split overnight rules at midnight before checking both sides of the week boundary.
export function scheduleWeek(rules: RuleDraft[]) {
    const days = week.map(() => [] as { start: number; end: number; index: number }[]);
    const conflicts = new Map<number, { day: number; other: number; start: number; end: number }>();
    rules.forEach((rule, index) => {
        const start = minutes(rule.start), end = minutes(rule.end);
        if (!Number.isFinite(start + end) || start === end) return;
        for (const day of rule.weekdays?.length ? rule.weekdays : week) {
            days[day].push({ start, end: end < start ? 1440 : end, index });
            if (end < start && end > 0) days[(day + 1) % 7].push({ start: 0, end, index });
        }
    });
    days.forEach((slots, day) => {
        slots.sort((a, b) => a.start - b.start);
        let previous = slots[0];
        for (const slot of slots.slice(1)) {
            if (slot.start < previous.end) {
                const overlap = { day, start: slot.start, end: Math.min(slot.end, previous.end) };
                conflicts.set(slot.index, { ...overlap, other: previous.index });
                conflicts.set(previous.index, { ...overlap, other: slot.index });
            }
            if (slot.end > previous.end) previous = slot;
        }
    });
    return { days, conflicts };
}

export function nextRange(days: ReturnType<typeof scheduleWeek>['days']) {
    const slots = days.flat().sort((a, b) => a.start - b.start);
    if (!slots.length) return { start: '09:00', end: '12:00' };
    let cursor = 0;
    for (const slot of [...slots, { start: 1440, end: 1440 }]) {
        if (slot.start > cursor) return { start: clock(cursor), end: clock(Math.min(cursor + 180, slot.start)) };
        cursor = Math.max(cursor, slot.end);
    }
    return { start: '09:00', end: '12:00' };
}
