import { PriceSelect } from './PriceControls';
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
            <div className={fx ? 'min-w-0' : 'col-span-2 grid grid-cols-2 items-center gap-3 font-medium'}>{t('currency')}
                <PriceSelect className="w-full" label={t('currency')} value={code} options={codes.map(c => ({ value: c, label: c }))}
                    onChange={next => change({ ...rules, exchange: next === 'USD' ? undefined : { code: next, per_usd: 0 } })} />
            </div>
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
