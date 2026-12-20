import { useTranslations } from 'use-intl';
import { rateKeys, type Rates, type PriceRules } from '@/api/model';
import { Input } from '@/components/ui/input';
import { Button } from '@/components/ui/button';

const labels = ['input', 'output', 'cacheRead', 'cacheWrite'];

function RateInputs({ value, change }: { value: Rates; change: (patch: Partial<Rates>) => void }) {
    const t = useTranslations('model.overlay');
    return <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
        {rateKeys.map((key, i) => <label key={key} className="min-w-0 text-xs">{t(labels[i])}
            <Input className="h-9 rounded-xl" type="number" min="0" step="any" required value={Number.isNaN(value[key]) ? '' : value[key]}
                onChange={e => change({ [key]: e.target.valueAsNumber })} />
        </label>)}
    </div>;
}

export function Advanced({ value, change, base }: { value: PriceRules; change: (rules: PriceRules) => void; base: Rates }) {
    const t = useTranslations('model');
    const tiers = value.tiers ?? [];
    const setTiers = (next: typeof tiers) => change({ ...value, tiers: next.length ? next : undefined });
    const seed = Object.fromEntries(rateKeys.map(key => [key, base[key]])) as Rates;
    return <section className="space-y-3 border-t pt-3 text-sm">
        <div className="flex items-center justify-between gap-2"><strong>{t('tiers')}</strong>
            <Button type="button" size="sm" variant="secondary" onClick={() => setTiers([...tiers, { ...seed, above: (tiers.at(-1)?.above ?? 0) + 200000 }])}>{t('addTier')}</Button>
        </div>
        {tiers.length > 0 && <p className="text-xs text-muted-foreground">{t('tierHint')}</p>}
        {tiers.map((tier, i) => {
            const update = (patch: Partial<typeof tier>) => setTiers(tiers.map((row, j) => i === j ? { ...row, ...patch } : row));
            return <fieldset key={i} className="space-y-2 rounded-xl border p-3">
                <div className="flex items-end gap-2">
                    <label className="flex-1 text-xs">{t('above')}
                        <Input type="number" className="h-9 rounded-xl" required min={(tiers[i - 1]?.above || 0) + 1} max={Number.MAX_SAFE_INTEGER} step="1" value={tier.above || ''} onChange={e => update({ above: +e.target.value })} />
                    </label>
                    <Button variant="ghost" type="button" onClick={() => setTiers(tiers.filter((_, j) => i !== j))}>{t('card.delete')}</Button>
                </div>
                <RateInputs value={tier} change={update} />
            </fieldset>;
        })}
    </section>;
}
