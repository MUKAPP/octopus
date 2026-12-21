import { useTranslations } from 'use-intl';
import type { PriceRules, Rates } from '@/api/model';
import { rateKeys } from '@/api/model';
import { Input } from '@/components/ui/input';

const codes = ['USD', 'CNY', 'EUR', 'GBP', 'JPY', 'HKD', 'TWD', 'KRW', 'SGD', 'CAD', 'AUD', 'INR'];

export function Currency({ rules, change, usd }: { rules: PriceRules; change: (rules: PriceRules) => void; usd?: Rates }) {
    const t = useTranslations('model');
    const fx = rules.exchange;
    const code = fx?.code ?? 'USD';
    return <div className="space-y-2 text-sm">
        <div className="grid grid-cols-2 items-end gap-3">
            <label className={fx ? undefined : 'col-span-2 grid grid-cols-2 items-center gap-3 font-medium'}>{t('currency')}
                <select className="block h-9 w-full rounded-xl border bg-card px-2 font-normal" value={code} onChange={e => change({
                    ...rules, exchange: e.target.value === 'USD' ? undefined : { code: e.target.value, per_usd: 0 },
                })}>
                    {codes.map(c => <option key={c}>{c}</option>)}
                </select>
            </label>
            {fx && <label>1 USD = ({code})
                <Input className="h-9 rounded-xl" type="number" required min="0.00000001" max="100000000" step="any" value={fx.per_usd || ''}
                    onChange={e => change({ ...rules, exchange: { code, per_usd: +e.target.value } })} />
            </label>}
        </div>
        <p className="text-xs text-muted-foreground">{t('currencyHint', { code })}</p>
        {fx && fx.per_usd > 0 && usd && <p className="text-xs tabular-nums">{t('order')} · USD<br />
            {rateKeys.map(k => Number(usd[k].toPrecision(10))).join(' / ')}</p>}
    </div>;
}
