import { PriceSelect, ExcludedDatePicker } from './PriceControls';
import { useEffect, useId, useRef, useState } from 'react';
import { ChevronDown, Clock, Plus, Trash2 } from 'lucide-react';
import { useTranslations } from 'use-intl';
import type { LLMPrice } from '@/api/model';
import { clock, nextRange, scheduleWeek, week, type PriceScheduleDraft, type RuleDraft } from './price-schedule';
import { Input } from '@/components/ui/input';
import { Button } from '@/components/ui/button';
import { Popover, PopoverAnchor, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { cn } from '@/lib/utils';

const zones = ['UTC', ...(Intl.supportedValuesOf?.('timeZone') ?? ['Asia/Shanghai'])];
const colors = ['bg-sky-500', 'bg-amber-500', 'bg-teal-500', 'bg-violet-500'];

const priceFields = [
    ['input', 'input'], ['output', 'output'], ['cache_read', 'cacheRead'], ['cache_write', 'cacheWrite'],
] as const;

const HOURS_START = Array.from({ length: 24 }, (_, i) => i);
const HOURS_END = Array.from({ length: 25 }, (_, i) => i);
const MINUTES = Array.from({ length: 60 }, (_, i) => i);
const START_PRESETS = ['00:00', '08:00', '09:00', '12:00', '18:00'] as const;
const END_PRESETS = ['09:00', '12:00', '18:00', '22:00', '24:00'] as const;

const START_PATTERN = '([01][0-9]|2[0-3]):[0-5][0-9]';
const END_PATTERN = '([01][0-9]|2[0-3]):[0-5][0-9]|24:00';

function padTimeUnit(n: number): string {
    return String(n).padStart(2, '0');
}

function parseScheduleTime(value: string, allowEndOfDay: boolean): { hour: number; minute: number } | null {
    const trimmed = value.trim();
    if (allowEndOfDay && trimmed === '24:00') {
        return { hour: 24, minute: 0 };
    }
    const match = /^([01]?\d|2[0-3]):([0-5]\d)$/.exec(trimmed);
    if (!match) return null;
    return { hour: Number(match[1]), minute: Number(match[2]) };
}

function formatScheduleTime(hour: number, minute: number): string {
    if (hour === 24) return '24:00';
    return `${padTimeUnit(hour)}:${padTimeUnit(minute)}`;
}

export function ScheduleTimeField({
    estimate = false,
    label,
    value,
    allowEndOfDay = false,
    onChange,
}: {
    label: string;
    value: string;
    allowEndOfDay?: boolean;
    estimate?: boolean;
    onChange: (value: string) => void;
}) {
    const t = useTranslations('model.schedule');
    const inputId = useId();
    const [open, setOpen] = useState(false);
    const [touched, setTouched] = useState(false);
    const hourListRef = useRef<HTMLDivElement | null>(null);
    const minuteListRef = useRef<HTMLDivElement | null>(null);
    const activeHourButtonRef = useRef<HTMLButtonElement | null>(null);
    const activeMinuteButtonRef = useRef<HTMLButtonElement | null>(null);

    const parsed = parseScheduleTime(value, allowEndOfDay);
    const hours = allowEndOfDay ? HOURS_END : HOURS_START;
    const presets = allowEndOfDay ? END_PRESETS : START_PRESETS;
    const isExactValid = parseScheduleTime(value, allowEndOfDay) !== null &&
        (!value.trim().includes(':') || /^(?:[01]\d|2[0-3]):[0-5]\d$|^24:00$/.test(value.trim())) &&
        (allowEndOfDay || value.trim() !== '24:00');
    const isInvalid = touched && !isExactValid;

    useEffect(() => {
        if (!open) return;
        const frame = requestAnimationFrame(() => {
            const scrollToCenter = (list: HTMLDivElement | null, target: HTMLButtonElement | null) => {
                if (!list || !target) return;
                list.scrollTop = Math.max(0, target.offsetTop - (list.clientHeight - target.offsetHeight) / 2);
            };
            scrollToCenter(hourListRef.current, activeHourButtonRef.current);
            scrollToCenter(minuteListRef.current, activeMinuteButtonRef.current);
        });
        return () => cancelAnimationFrame(frame);
    }, [open]);

    const handleBlur = () => {
        setTouched(true);
        const normalized = parsed ? formatScheduleTime(parsed.hour, parsed.minute) : value.trim();
        if (normalized !== value) {
            onChange(normalized);
        }
    };

    const handleSelectHour = (hour: number) => {
        setTouched(false);
        if (hour === 24) {
            onChange('24:00');
            return;
        }
        const nextMinute = parsed && parsed.hour !== 24 ? parsed.minute : 0;
        onChange(formatScheduleTime(hour, nextMinute));
    };

    const handleSelectMinute = (minute: number) => {
        if (parsed?.hour === 24 && minute !== 0) return;
        setTouched(false);
        const nextHour = parsed && parsed.hour !== 24 ? parsed.hour : 0;
        onChange(formatScheduleTime(nextHour, minute));
    };

    return (
        <div className="grid min-w-0 gap-1">
            <label htmlFor={inputId} className={estimate ? 'sr-only' : 'text-xs text-muted-foreground'}>
                {label}
            </label>
            <div className="relative flex min-w-0 items-center">
                <Input
                    id={inputId}
                    type="text"
                    inputMode="numeric"
                    autoComplete="off"
                    required={!estimate}
                    pattern={estimate ? undefined : allowEndOfDay ? END_PATTERN : START_PATTERN}
                    placeholder={allowEndOfDay ? '24:00' : '09:00'}
                    aria-invalid={isInvalid || undefined}
                    value={value}
                    onChange={(event) => {
                        setTouched(false);
                        onChange(event.target.value);
                    }}
                    onBlur={handleBlur}
                    className="h-9 min-w-0 rounded-xl pr-9 tabular-nums text-base sm:text-sm"
                />
                <Popover open={open} onOpenChange={setOpen}>
                    <PopoverTrigger asChild>
                        <button
                            type="button"
                            aria-label={t('pickTime', { label })}
                            className="focus-visible:outline-2 focus-visible:outline-ring absolute right-1 inline-flex size-7 items-center justify-center rounded-lg text-muted-foreground transition-colors motion-reduce:transition-none hover:bg-muted hover:text-foreground"
                        >
                            <Clock className="size-4" aria-hidden="true" />
                        </button>
                    </PopoverTrigger>
                    <PopoverContent
                        align="end"
                        side="bottom"
                        sideOffset={6}
                        className="z-[70] w-64 rounded-2xl border border-border/60 bg-card p-3 shadow-xl"
                    >
                        <div className="flex items-center justify-between gap-2 pb-2">
                            <div className="flex items-baseline gap-2 min-w-0">
                                <span className="text-xs font-medium text-muted-foreground">{label}</span>
                                <span className="text-xs font-semibold tabular-nums text-foreground">
                                    {parsed ? formatScheduleTime(parsed.hour, parsed.minute) : (allowEndOfDay ? '00:00–24:00' : '00:00–23:59')}
                                </span>
                            </div>
                            <Button
                                type="button"
                                size="sm"
                                variant="secondary"
                                className="h-6 rounded-lg px-2 text-xs"
                                onClick={() => setOpen(false)}
                            >
                                {t('done')}
                            </Button>
                        </div>

                        <div className="flex flex-wrap gap-1 border-y border-border/60 py-2">
                            {presets.map((preset) => {
                                const isActive = parsed !== null && formatScheduleTime(parsed.hour, parsed.minute) === preset;
                                return (
                                    <button
                                        key={preset}
                                        type="button"
                                        onClick={() => {
                                            setTouched(false);
                                            onChange(preset);
                                            setOpen(false);
                                        }}
                                        className={cn(
                                            'rounded-lg border px-2 py-1 text-xs tabular-nums transition-[color,background-color,transform] motion-safe:active:scale-[0.98] motion-reduce:transition-none focus-visible:outline-2 focus-visible:outline-ring',
                                            isActive
                                                ? 'border-primary/30 bg-primary/10 font-medium text-primary'
                                                : 'border-border/70 bg-muted/30 text-muted-foreground hover:bg-muted hover:text-foreground'
                                        )}
                                    >
                                        {preset}
                                    </button>
                                );
                            })}
                        </div>

                        <div className="grid grid-cols-2 gap-2 pt-2">
                            <div className="min-w-0">
                                <p className="px-1.5 pb-1 text-[11px] font-medium text-muted-foreground">{t('hour')}</p>
                                <div ref={hourListRef} className="scrollbar relative h-44 space-y-0.5 overflow-y-auto px-0.5">
                                    {hours.map((hour) => {
                                        const selected = parsed?.hour === hour;
                                        return (
                                            <button
                                                key={hour}
                                                ref={selected ? activeHourButtonRef : undefined}
                                                type="button"
                                                onClick={() => handleSelectHour(hour)}
                                                className={cn(
                                                    'flex h-7 w-full items-center justify-center rounded-lg text-xs tabular-nums transition-colors motion-reduce:transition-none focus-visible:outline-2 focus-visible:outline-ring',
                                                    selected
                                                        ? 'bg-primary text-primary-foreground font-medium'
                                                        : 'text-foreground hover:bg-muted'
                                                )}
                                            >
                                                {padTimeUnit(hour)}
                                            </button>
                                        );
                                    })}
                                </div>
                            </div>
                            <div className="min-w-0">
                                <p className="px-1.5 pb-1 text-[11px] font-medium text-muted-foreground">{t('minute')}</p>
                                <div ref={minuteListRef} className="scrollbar relative h-44 space-y-0.5 overflow-y-auto px-0.5">
                                    {MINUTES.map((minute) => {
                                        const selected = parsed?.minute === minute;
                                        const disabled = parsed?.hour === 24 && minute !== 0;
                                        return (
                                            <button
                                                key={minute}
                                                ref={selected ? activeMinuteButtonRef : undefined}
                                                type="button"
                                                disabled={disabled}
                                                onClick={() => handleSelectMinute(minute)}
                                                className={cn(
                                                    'flex h-7 w-full items-center justify-center rounded-lg text-xs tabular-nums transition-colors motion-reduce:transition-none focus-visible:outline-2 focus-visible:outline-ring',
                                                    selected
                                                        ? 'bg-primary text-primary-foreground font-medium'
                                                        : 'text-foreground hover:bg-muted',
                                                    disabled && 'cursor-not-allowed opacity-35 hover:bg-transparent'
                                                )}
                                            >
                                                {padTimeUnit(minute)}
                                            </button>
                                        );
                                    })}
                                </div>
                            </div>
                        </div>
                    </PopoverContent>
                </Popover>
            </div>
        </div>
    );
}

interface Props {
    value: PriceScheduleDraft | null;
    basePrice: LLMPrice;
    onChange: (value: PriceScheduleDraft | null) => void;
}

export function PriceScheduleEditor({ value, basePrice, onChange }: Props) {
    const t = useTranslations('model.schedule');
    const id = useId();
    const timezoneId = useId();
    const timezoneInput = useRef<HTMLInputElement | null>(null);
    const excludedDatesId = useId();
    const [zonesOpen, setZonesOpen] = useState(false);
    const [zoneFilter, setZoneFilter] = useState('');
    const { days, conflicts } = scheduleWeek(value?.rules ?? []);
    const dates = [...new Set(value?.excludedDates.split(/[,，\s]+/).filter(Boolean))];
    const matchingZones = zonesOpen ? zones.filter(zone => zone.toLowerCase().includes(zoneFilter)) : [];
    let offset = '';
    try {
        offset = new Intl.DateTimeFormat('en', { timeZone: value?.timezone.trim(), timeZoneName: 'longOffset' }).formatToParts().find(p => p.type === 'timeZoneName')?.value ?? '';
    } catch { /* Empty offset marks invalid input. */ }
    const addDates = (first: string, last: string) => {
        if (!value) return;
        const selected = new Set(dates);
        for (let day = Date.parse(first); day <= Date.parse(last); day += 86400000) selected.add(new Date(day).toISOString().slice(0, 10));
        onChange({ ...value, excludedDates: [...selected].sort().join(', ') });
    };
    const addRule = () => {
        const rule: RuleDraft = {
            name: '', ...nextRange(days), weekdays: [],
            input: basePrice.input, output: basePrice.output,
            cache_read: basePrice.cache_read, cache_write: basePrice.cache_write,
        };
        onChange(value ? { ...value, rules: [...value.rules, rule] } : {
            timezone: Intl.DateTimeFormat().resolvedOptions().timeZone || 'Asia/Shanghai', excludedDates: '', rules: [rule],
        });
    };
    const updateRule = (index: number, patch: Partial<RuleDraft>) => {
        if (value) onChange({ ...value, rules: value.rules.map((rule, i) => i === index ? { ...rule, ...patch } : rule) });
    };

    return (
        <section className="min-w-0 space-y-3 border-t border-border pt-4" aria-labelledby={id}>
            <div className="flex flex-wrap items-center justify-between gap-2">
                <h4 id={id} className="text-sm font-semibold">{t('title')}</h4>
                <Button type="button" size="sm" variant="secondary" className="rounded-xl" onClick={addRule}>
                    <Plus className="size-3.5" />{t('add')}
                </Button>
            </div>
            {value && <>
                <p className="text-xs leading-relaxed text-muted-foreground">{t('hint')}</p>
                <div className="grid min-w-0 grid-cols-1 gap-3 sm:grid-cols-2">
                    <div className="grid min-w-0 gap-1">
                        <label htmlFor={timezoneId} className="text-xs text-muted-foreground">
                            {t('timezone')} · {offset || t('badZone')}
                        </label>
                        <Popover open={zonesOpen && !!matchingZones.length} onOpenChange={open => { setZonesOpen(open); setZoneFilter(''); }}>
                            <PopoverAnchor asChild>
                                <div className="relative min-w-0">
                                    <Input id={timezoneId} value={value.timezone} autoComplete="off" required
                                        ref={node => { timezoneInput.current = node; node?.setCustomValidity(offset ? '' : t('badZone')); }}
                                        onChange={event => {
                                            const zone = event.target.value;
                                            onChange({ ...value, timezone: zone });
                                            setZoneFilter(zone.toLowerCase());
                                            setZonesOpen(true);
                                        }}
                                        placeholder="Asia/Shanghai" className="h-9 rounded-xl pr-9 text-base sm:text-sm" />
                                    <PopoverTrigger asChild>
                                        <Button type="button" variant="ghost" aria-label={t('timezone')} className="absolute top-1 right-1 size-7 rounded-lg p-0"><ChevronDown /></Button>
                                    </PopoverTrigger>
                                </div>
                            </PopoverAnchor>
                            <PopoverContent align="start" className="scrollbar z-[70] max-h-56 w-(--radix-popover-trigger-width) overflow-y-auto rounded-2xl p-1"
                                onOpenAutoFocus={event => { if (document.activeElement === timezoneInput.current) event.preventDefault(); }}
                                onCloseAutoFocus={event => { if (document.activeElement === timezoneInput.current) event.preventDefault(); }}
                                onInteractOutside={event => { if (event.target === timezoneInput.current) event.preventDefault(); }}>
                                {matchingZones.map(zone => (
                                    <button key={zone} type="button" className="block w-full rounded-lg px-2 py-2 text-left text-sm break-all transition-colors motion-reduce:transition-none hover:bg-accent hover:text-accent-foreground focus-visible:bg-accent focus-visible:text-accent-foreground aria-pressed:bg-muted"
                                        aria-pressed={zone === value.timezone} onClick={() => { onChange({ ...value, timezone: zone }); setZonesOpen(false); }}>
                                        {zone}
                                    </button>
                                ))}
                            </PopoverContent>
                        </Popover>
                    </div>
                    <div className="grid min-w-0 gap-1">
                        <label htmlFor={excludedDatesId} className="text-xs text-muted-foreground">
                            {t('excludedDates')}
                        </label>
                        <Input
                            id={excludedDatesId}
                            value={value.excludedDates}
                            onChange={event => onChange({ ...value, excludedDates: event.target.value })}
                            placeholder={t('datesPlaceholder')}
                            className="h-9 rounded-xl text-base sm:text-sm"
                        />
                    </div>
                    <div className="sm:col-span-2 flex flex-wrap items-center gap-2">
                        <ExcludedDatePicker add={addDates} />
                        {dates.map(date => <button key={date} type="button" className="rounded-full bg-muted px-2 py-1 text-xs transition-colors motion-reduce:transition-none hover:bg-muted/70 hover:text-foreground focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring" onClick={() => onChange({ ...value, excludedDates: dates.filter(d => d !== date).join(', ') })}>{date} ×</button>)}
                    </div>
                    <p className="sm:col-span-2 text-xs leading-relaxed text-muted-foreground">{t('datesHint')}</p>
                </div>
                <div className="space-y-1 rounded-xl border p-3 text-xs text-muted-foreground">
                    <p>{t('timeline')}</p>
                    <div className="ml-6 flex justify-between tabular-nums">{['00', '06', '12', '18', '24'].map(h => <span key={h}>{h}</span>)}</div>
                    {week.map(day => <div key={day} className="flex items-center">
                        <span className="w-6">{t('day' + day)}</span>
                        <div className="relative h-3 flex-1 overflow-hidden rounded bg-muted">
                            {days[day].map(({ start, end, index }) => <div key={index + '-' + start} className={cn('absolute inset-y-0 border-r border-card', colors[index % colors.length])}
                                style={{ left: start / 14.4 + '%', width: (end - start) / 14.4 + '%' }} title={(value.rules[index].name || t('rule', { number: index + 1 })) + ' ' + clock(start) + '–' + clock(end)} />)}
                        </div>
                    </div>)}
                </div>
                {value.rules.map((rule, index) => {
                    const conflict = conflicts.get(index);
                    const error = conflict ? t('conflict', { number: conflict.other + 1, day: t('day' + conflict.day), range: clock(conflict.start) + '–' + clock(conflict.end) }) : rule.start === rule.end ? t('same') : '';
                    return <fieldset key={index} className="price-reveal min-w-0 space-y-3 rounded-2xl border border-border/80 bg-muted/20 p-3.5">
                    <legend className="px-1.5 text-xs font-medium text-muted-foreground"><span className={cn('mr-1 inline-block size-2 rounded-full', colors[index % colors.length])} />{t('rule', { number: index + 1 })}</legend>
                    {error && <p role="alert" className="text-xs text-destructive">{error}</p>}
                    <div className="flex items-center gap-2">
                        <Input ref={node => { node?.setCustomValidity(error); }} aria-label={t('name')} placeholder={t('name')} value={rule.name}
                            onChange={event => updateRule(index, { name: event.target.value })} className="h-9 min-w-0 rounded-xl text-base sm:text-sm" />
                        <Button type="button" size="icon" variant="ghost" aria-label={t('remove', { number: index + 1 })}
                            className="shrink-0 rounded-xl text-muted-foreground hover:bg-destructive/10 hover:text-destructive"
                            onClick={() => {
                                const rules = value.rules.filter((_, i) => i !== index);
                                onChange(rules.length ? { ...value, rules } : null);
                            }}><Trash2 className="size-4" /></Button>
                    </div>
                    <div className="grid min-w-0 grid-cols-1 gap-2.5 min-[360px]:grid-cols-2">
                        <ScheduleTimeField
                            label={t('start')}
                            value={rule.start}
                            onChange={(start) => updateRule(index, { start })}
                        />
                        <ScheduleTimeField
                            label={t('end')}
                            allowEndOfDay
                            value={rule.end}
                            onChange={(end) => updateRule(index, { end })}
                        />
                    </div>
                    <div className="space-y-1.5">
                        <p className="text-xs text-muted-foreground">{t('weekdays')}</p>
                        <div className="flex flex-wrap gap-1" role="group" aria-label={t('weekdays')}>
                            {(['daily', 'workdays', 'weekend'] as const).map((key, i) => <Button className="rounded-xl" key={key} type="button" size="sm" variant="secondary" onClick={() => updateRule(index, { weekdays: [[], week.slice(0, 5), [6, 0]][i] })}>{t(key)}</Button>)}
                            <div className="basis-full" />
                            {week.map(day => {
                                const selected = !rule.weekdays?.length || rule.weekdays.includes(day);
                                return <button key={day} type="button" aria-pressed={selected}
                                    className={'rounded-lg border px-2.5 py-1.5 text-xs transition-colors motion-reduce:transition-none focus-visible:outline-2 focus-visible:outline-ring ' + (selected ? 'border-primary/30 bg-primary/10 text-primary hover:bg-primary/15' : 'border-border text-muted-foreground hover:bg-muted/60 hover:text-foreground')}
                                    onClick={() => {
                                        const days = rule.weekdays?.length ? rule.weekdays : [0, 1, 2, 3, 4, 5, 6];
                                        if (selected && days.length === 1) return;
                                        updateRule(index, { weekdays: selected ? days.filter(d => d !== day) : [...days, day] });
                                    }}>{t('day' + day)}</button>;
                            })}
                        </div>
                    </div>
                    <div className="flex flex-wrap items-center gap-2">
                        <PriceSelect label={t('ratio')} value={rule.multiplier === undefined ? 'fixed' : 'ratio'}
                            options={['fixed', 'ratio'].map(value => ({ value, label: t(value) }))}
                            onChange={mode => updateRule(index, { multiplier: mode === 'fixed' ? undefined : 1 })} />
                        {rule.multiplier !== undefined && <>
                            <Input type="number" className="w-24 rounded-xl" aria-label={t('ratio')} required min="0" step="any" value={rule.multiplier} onChange={e => updateRule(index, { multiplier: e.target.value === '' ? '' : Number(e.target.value) })} />
                            {[0.5, 0.7, 0.8, 0.9, 2].map(m => <button type="button" className="rounded-lg border border-border px-2 py-1 text-xs transition-colors motion-reduce:transition-none hover:bg-muted hover:text-foreground focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring" key={m} onClick={() => updateRule(index, { multiplier: m })}>{m}×</button>)}
                        </>}
                    </div>
                    <div className="grid min-w-0 grid-cols-2 gap-2.5 sm:grid-cols-4">
                        {priceFields.map(([field, key]) => <label key={field} className="grid min-w-0 gap-1 text-xs text-muted-foreground">
                            {t(key)}
                            <Input type="number" min="0" step="any" required disabled={rule.multiplier !== undefined} value={rule.multiplier === undefined ? rule[field] : Number((basePrice[field] * Number(rule.multiplier)).toPrecision(12))}
                                onChange={event => updateRule(index, { [field]: event.target.value === '' ? '' : Number(event.target.value) })}
                                className="h-9 min-w-0 rounded-xl tabular-nums text-base sm:text-sm" />
                        </label>)}
                    </div>
                </fieldset>;
                })}
            </>}
        </section>
    );
}
