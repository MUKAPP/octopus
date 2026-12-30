import { useState, type ComponentProps } from 'react';
import { format } from 'date-fns';
import { enUS, zhCN, zhTW } from 'date-fns/locale';
import { CalendarDays } from 'lucide-react';
import type { DateRange } from 'react-day-picker';
import { useLocale, useTranslations } from 'use-intl';
import { Button } from '@/components/ui/button';
import { Calendar } from '@/components/ui/calendar';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { cn } from '@/lib/utils';
import './price-motion.css';

export function PriceSelect({ label, value, options, onChange, className }: {
    label: string;
    value: string;
    options: { value: string; label: string }[];
    onChange: (value: string) => void;
    className?: string;
}) {
    return <Select value={value} onValueChange={onChange} disabled={!options.length}>
        <SelectTrigger aria-label={label} className={cn('min-w-0 max-w-full rounded-xl font-normal [&_[data-slot=select-value]]:block [&_[data-slot=select-value]]:truncate', className)}>
            <SelectValue placeholder={label} />
        </SelectTrigger>
        <SelectContent align="start" collisionPadding={8} className="z-[70] max-w-[calc(100vw-1rem)] rounded-2xl">
            {options.map(item => <SelectItem key={item.value} value={item.value} className="break-all">{item.label}</SelectItem>)}
        </SelectContent>
    </Select>;
}

function PriceCalendar(props: ComponentProps<typeof Calendar>) {
    const locale = useLocale();
    return <Calendar autoFocus locale={locale === 'zh-Hans' ? zhCN : locale === 'zh-Hant' ? zhTW : enUS} {...props} />;
}

const panel = 'scrollbar scrollbar-touch-passive z-[70] w-auto max-h-(--radix-popover-content-available-height) overflow-y-auto rounded-2xl p-0';

export function ExcludedDatePicker({ add }: { add: (first: string, last: string) => void }) {
    const t = useTranslations('model.schedule');
    const [open, setOpen] = useState(false);
    const [range, setRange] = useState<DateRange>();
    const first = range?.from && format(range.from, 'yyyy-MM-dd');
    const last = range?.to && format(range.to, 'yyyy-MM-dd');
    return <Popover open={open} onOpenChange={setOpen}>
        <PopoverTrigger asChild>
            <Button type="button" variant="outline" className="rounded-xl"><CalendarDays />{t('range')}</Button>
        </PopoverTrigger>
        <PopoverContent align="start" className={panel} collisionPadding={8}>
            <PriceCalendar mode="range" min={1} max={365} selected={range} onSelect={setRange} defaultMonth={range?.from} />
            <div className="grid gap-2 border-t p-3">
                <p className="text-center text-xs tabular-nums" role="status">{first ? last ? first + ' – ' + last : first : t('excludedDates')}</p>
                <Button type="button" className="rounded-xl" disabled={!first} onClick={() => {
                    if (!first) return;
                    add(first, last ?? first);
                    setRange(undefined);
                    setOpen(false);
                }}>{t('range')}</Button>
            </div>
        </PopoverContent>
    </Popover>;
}

export function EstimateDatePicker({ value, onChange }: { value: string; onChange: (date: string) => void }) {
    const t = useTranslations('model');
    const [open, setOpen] = useState(false);
    const date = new Date(value + 'T00:00:00');
    return <Popover open={open} onOpenChange={setOpen}>
        <PopoverTrigger asChild>
            <Button type="button" variant="outline" aria-label={t('when') + ' ' + value} className="w-full gap-1 rounded-xl px-2 font-normal tabular-nums"><CalendarDays />{value}</Button>
        </PopoverTrigger>
        <PopoverContent align="start" className={panel} collisionPadding={8}>
            <PriceCalendar mode="single" required defaultMonth={date} selected={date} onSelect={day => {
                onChange(format(day, 'yyyy-MM-dd'));
                setOpen(false);
            }} />
        </PopoverContent>
    </Popover>;
}
