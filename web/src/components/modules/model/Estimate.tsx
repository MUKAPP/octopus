import { useState } from 'react';
import { useTranslations } from 'use-intl';
import { rateKeys, useEstimate, type LLMInfo } from '@/api/model';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';

const labels = ['input', 'output', 'cacheRead', 'cacheWrite'];
const dollars = (n: number) => '$' + Number(n.toPrecision(7));

export function Estimate({ model }: { model: LLMInfo }) {
    const t = useTranslations('model');
    const estimate = useEstimate();
    const [at, setAt] = useState(() => {
        const now = new Date();
        return new Date(now.getTime() - now.getTimezoneOffset() * 60000).toISOString().slice(0, 16);
    });
    const [counts, setCounts] = useState({ input: '1000', output: '500', cache_read: '0', cache_write: '0' });
    const usage = { input: +counts.input, output: +counts.output, cache_read: +counts.cache_read, cache_write: +counts.cache_write };
    const invalid = rateKeys.some(k => !counts[k] || !Number.isSafeInteger(usage[k]) || usage[k] < 0) || usage.cache_read + usage.cache_write > usage.input;
    const request = { model, usage, at: at ? new Date(at).toISOString() : '' };
    const current = JSON.stringify(request) === JSON.stringify(estimate.variables);
    const result = current && estimate.data;
    return <details className="rounded-xl border p-3 text-sm">
        <summary className="cursor-pointer font-medium">{t('estimate')}</summary>
        <div className="mt-3 grid gap-2">
            <label>{t('when')}<Input type="datetime-local" value={at} onChange={e => setAt(e.target.value)} /></label>
            <p className="text-xs text-muted-foreground">{t('usage')}</p>
            <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
                {rateKeys.map((key, i) => <label key={key}>{t('overlay.' + labels[i])}
                    <Input inputMode="numeric" value={counts[key]} onChange={e => setCounts({ ...counts, [key]: e.target.value })} />
                    {result && <span className="text-xs tabular-nums">{dollars(result.cost[key])}</span>}
                </label>)}
            </div>
            {invalid && <p className="text-destructive">{t('invalidUsage')}</p>}
            <Button type="button" variant="secondary" disabled={invalid || !at || estimate.isPending} onClick={e => {
                if (e.currentTarget.form?.reportValidity()) estimate.mutate(request);
            }}>{t('estimate')}</Button>
            {current && estimate.error && <p role="alert">{estimate.error.message}</p>}
            {result && <p className="tabular-nums">{result.source === 'missing' && t('noPreset') + ' · '}
                {result.above > 0 && t('above') + ' ' + result.above + ' · '}
                {result.rule ? t('schedule.rule', { number: result.rule }) : t('base')} · {t('total')} {dollars(rateKeys.reduce((n, k) => n + result.cost[k], 0))}
                {' / '}{t('base')} {dollars(rateKeys.reduce((n, k) => n + result.base[k], 0))}</p>}
        </div>
    </details>;
}
