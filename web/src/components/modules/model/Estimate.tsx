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
    const [at, setAt] = useState(() => {
        const now = new Date();
        return new Date(now.getTime() - now.getTimezoneOffset() * 60000).toISOString().slice(0, 16);
    });
    const [counts, setCounts] = useState({ input: '1000', output: '500', cache_read: '0', cache_write: '0', write_5m: '0', write_1h: '0' });
    const { data: channels } = useModelChannelList();
    const [channel, setChannel] = useState(0);
    const channel_id = model.rules?.channels?.some(c => c.channel_id === channel) ? channel : 0;
    const usage = { channel_id, write_5m: +counts.write_5m, write_1h: +counts.write_1h, input: +counts.input, output: +counts.output, cache_read: +counts.cache_read, cache_write: +counts.cache_write };
    const invalid = ([...rateKeys, 'write_5m', 'write_1h'] as const).some(k => !counts[k] || !Number.isSafeInteger(usage[k]) || usage[k] < 0) || usage.cache_read + usage.cache_write > usage.input || usage.write_5m + usage.write_1h > usage.cache_write;
    const request = { model, usage, at: at ? new Date(at).toISOString() : '' };
    const current = JSON.stringify(request) === JSON.stringify(estimate.variables);
    const result = current && estimate.data;
    return <details className="group/estimate rounded-2xl border bg-muted/25 p-3 text-sm">
        <summary className="flex min-h-8 cursor-pointer list-none items-center gap-2 font-medium">
            <Calculator className="size-4 text-muted-foreground" />{t('estimate')}
            <ChevronDown className="ml-auto size-4 group-open/estimate:rotate-180" />
        </summary>
        <div className="mt-3 grid gap-2">
            <label>{t('when')}<Input type="datetime-local" value={at} onChange={e => setAt(e.target.value)} /></label>
            {!!model.rules?.channels?.length && <select className="h-9 w-full rounded-xl border bg-card px-2" aria-label={t('channels')} value={channel_id} onChange={e => setChannel(+e.target.value)}>
                <option value={0}>{t('defaultChannel')}</option>
                {model.rules.channels.map(row => <option key={row.channel_id} value={row.channel_id}>{channels?.find(c => c.channel_id === row.channel_id)?.channel_name} · #{row.channel_id}</option>)}
            </select>}
            <p className="text-xs text-muted-foreground">{t('usage')}</p>
            <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
                {rateKeys.map((key, i) => <label key={key}>{t('overlay.' + labels[i])}
                    <Input inputMode="numeric" value={counts[key]} onChange={e => setCounts({ ...counts, [key]: e.target.value })} />
                    {result && <span className="text-xs tabular-nums">{money(result.cost[key])}</span>}
                </label>)}
            </div>
            <p className="text-xs text-muted-foreground">{t('ttlCount')}</p>
            <div className="grid grid-cols-2 gap-2">
                {(['write_5m', 'write_1h'] as const).map(key => <label key={key}>{t(key)}
                    <Input inputMode="numeric" value={counts[key]} onChange={e => setCounts({ ...counts, [key]: e.target.value })} />
                </label>)}
            </div>
            {invalid && <p className="text-destructive">{t('invalidUsage')}</p>}
            <Button type="button" variant="secondary" disabled={invalid || !at || estimate.isPending} onClick={e => {
                if (e.currentTarget.form?.reportValidity()) estimate.mutate(request);
            }}>{estimate.isPending && <Loader2 className="animate-spin motion-reduce:animate-none" />}{t('estimate')}</Button>
            {current && estimate.error && <p role="alert">{estimate.error.message}</p>}
            {result && <div role="status" className="space-y-1 rounded-xl border bg-card p-3 tabular-nums [overflow-wrap:anywhere]">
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
