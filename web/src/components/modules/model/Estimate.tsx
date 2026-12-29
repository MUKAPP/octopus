import { format } from 'date-fns';
import { ScheduleTimeField } from './PriceScheduleEditor';
import { PriceSelect, EstimateDatePicker } from './PriceControls';
import { Calculator, ChevronDown, Loader2 } from 'lucide-react';
import { useState } from 'react';
import { useTranslations } from 'use-intl';
import { useModelChannelList, rateKeys, useEstimate, type LLMInfo } from '@/api/model';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';

const labels = ['input', 'output', 'cacheRead', 'cacheWrite'];
const dollars = (n: number) => '$' + Number(n.toPrecision(7));

export function Estimate({ model }: { model: LLMInfo }) {
    const t = useTranslations('model');
    const fx = model.rules?.exchange;
    const money = (n: number) => fx ? dollars(n) + ' ≈ ' + Number((n * fx.per_usd).toPrecision(7)) + ' ' + fx.code : dollars(n);
    const estimate = useEstimate();
    const [now] = useState(() => new Date());
    const [day, setDay] = useState(() => format(now, 'yyyy-MM-dd'));
    const [time, setTime] = useState(() => format(now, 'HH:mm'));
    const at = /^([01]\d|2[0-3]):[0-5]\d$/.test(time) ? day + 'T' + time : '';
    const [counts, setCounts] = useState({ input: '1000', output: '500', cache_read: '0', cache_write: '0', write_5m: '0', write_1h: '0' });
    const { data: channels } = useModelChannelList();
    const [channel, setChannel] = useState(0);
    const channel_id = model.rules?.channels?.some(c => c.channel_id === channel) ? channel : 0;
    const usage = { channel_id, write_5m: +counts.write_5m, write_1h: +counts.write_1h, input: +counts.input, output: +counts.output, cache_read: +counts.cache_read, cache_write: +counts.cache_write };
    const invalid = ([...rateKeys, 'write_5m', 'write_1h'] as const).some(k => !counts[k] || !Number.isSafeInteger(usage[k]) || usage[k] < 0) || usage.cache_read + usage.cache_write > usage.input || usage.write_5m + usage.write_1h > usage.cache_write;
    const request = { model, usage, at: at ? new Date(at).toISOString() : '' };
    const current = JSON.stringify(request) === JSON.stringify(estimate.variables);
    const result = current && estimate.data;
    return <details className="price-disclosure group/estimate rounded-2xl border bg-muted/25 p-3 text-sm">
        <summary className="action-row flex min-h-8 cursor-pointer list-none items-center gap-2 font-medium">
            <Calculator className="size-4 text-muted-foreground" />{t('estimate')}
            <ChevronDown className="ml-auto size-4 transition-transform duration-200 ease-emphasized motion-reduce:transition-none group-open/estimate:rotate-180" />
        </summary>
        <div className="mt-3 -mx-1 grid gap-2 px-1 pb-1">
            <div className="grid gap-1">
                <span>{t('when')}</span>
                <div className="grid min-w-0 grid-cols-[minmax(8.25rem,1fr)_minmax(0,1fr)] gap-2">
                    <EstimateDatePicker value={day} onChange={setDay} />
                    <ScheduleTimeField estimate label={t('when')} value={time} onChange={setTime} />
                </div>
            </div>
            {!!model.rules?.channels?.length && <PriceSelect className="w-full" label={t('channels')} value={String(channel_id)} onChange={id => setChannel(Number(id))}
                options={[{ value: '0', label: t('defaultChannel') }, ...model.rules.channels.map(row => ({
                    value: String(row.channel_id), label: (channels?.find(c => c.channel_id === row.channel_id)?.channel_name ?? '') + ' · #' + row.channel_id,
                }))]} />}
            <p className="text-xs text-muted-foreground">{t('usage')}</p>
            <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
                {rateKeys.map((key, i) => <label key={key}>{t('overlay.' + labels[i])}
                    <Input className="rounded-xl" inputMode="numeric" value={counts[key]} onChange={e => setCounts({ ...counts, [key]: e.target.value })} />
                    {result && <span className="text-xs tabular-nums">{money(result.cost[key])}</span>}
                </label>)}
            </div>
            <p className="text-xs text-muted-foreground">{t('ttlCount')}</p>
            <div className="grid grid-cols-2 gap-2">
                {(['write_5m', 'write_1h'] as const).map(key => <label key={key}>{t(key)}
                    <Input className="rounded-xl" inputMode="numeric" value={counts[key]} onChange={e => setCounts({ ...counts, [key]: e.target.value })} />
                </label>)}
            </div>
            {invalid && <p role="alert" className="text-destructive">{t('invalidUsage')}</p>}
            <Button className="rounded-xl" type="button" variant="secondary" disabled={invalid || !at || estimate.isPending} onClick={e => {
                if (e.currentTarget.form?.reportValidity()) estimate.mutate(request);
            }}>{estimate.isPending && <Loader2 className="animate-spin motion-reduce:animate-none" />}{t('estimate')}</Button>
            {current && estimate.error && <p role="alert" className="text-destructive">{estimate.error.message}</p>}
            {result && <div role="status" className="price-reveal space-y-1 rounded-xl border bg-card p-3 tabular-nums [overflow-wrap:anywhere]">
                <p className="text-xs text-muted-foreground">{result.source === 'missing' && t('noPreset') + ' · '}
                {result.channel_id > 0 && '#' + result.channel_id + ' · '}
                {result.above > 0 && t('above') + ' ' + result.above + ' · '}
                {result.rule ? t('schedule.rule', { number: result.rule }) : t('base')}</p>
                <p className="text-base font-semibold">{t('total')} {money(rateKeys.reduce((n, k) => n + result.cost[k], 0))}</p>
                <p className="text-xs text-muted-foreground">{t('base')} {money(rateKeys.reduce((n, k) => n + result.base[k], 0))}</p>
            </div>}
        </div>
    </details>;
}
