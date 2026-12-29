import { PriceSelect } from './PriceControls';
import type { ReactNode } from 'react';
import { ChevronDown, Clock3, Layers, Network, type LucideIcon } from 'lucide-react';
import { useTranslations } from 'use-intl';
import { useModelChannelList, rateKeys, type Rates, type PriceRules } from '@/api/model';
import { Input } from '@/components/ui/input';
import { Button } from '@/components/ui/button';

const labels = ['input', 'output', 'cacheRead', 'cacheWrite'];

function RuleSection({ title, icon: Icon, count, children }: {
    title: string; icon: LucideIcon; count: number; children: ReactNode;
}) {
    return <details className="price-disclosure group/rule min-w-0" onInvalidCapture={event => { event.currentTarget.open = true; }}>
        <summary className="action-row flex min-h-11 cursor-pointer list-none items-center gap-2.5 rounded-xl px-3 font-medium hover:bg-muted/50 focus-visible:ring-2 focus-visible:ring-ring [&::-webkit-details-marker]:hidden">
            <Icon aria-hidden className="size-4 shrink-0 text-muted-foreground" />
            {title}
            {count > 0 && <span className="rounded-full bg-primary/10 px-2 text-xs leading-5 tabular-nums text-primary">{count}</span>}
            <ChevronDown aria-hidden className="ml-auto size-4 shrink-0 text-muted-foreground transition-transform duration-200 ease-emphasized motion-reduce:transition-none group-open/rule:rotate-180" />
        </summary>
        <div className="space-y-2 px-3 pb-3">{children}</div>
    </details>;
}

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
    const { data } = useModelChannelList();
    const names = new Map(data?.map(c => [c.channel_id, c.channel_name]));
    const channels = value.channels ?? [];
    const setChannels = (next: typeof channels) => change({ ...value, channels: next.length ? next : undefined });
    const tiers = value.tiers ?? [];
    const setTiers = (next: typeof tiers) => change({ ...value, tiers: next.length ? next : undefined });
    const seed = Object.fromEntries(rateKeys.map(key => [key, base[key]])) as Rates;
    return <section className="min-w-0 divide-y rounded-2xl border text-sm">
        <RuleSection title={t('tiers')} icon={Layers} count={tiers.length}>
            <p className="text-xs text-muted-foreground">{t('tierHint')}</p>
            {tiers.map((tier, i) => {
                const update = (patch: Partial<typeof tier>) => setTiers(tiers.map((row, j) => i === j ? { ...row, ...patch } : row));
                return <fieldset key={i} className="price-reveal min-w-0 space-y-2 rounded-xl border p-3">
                    <div className="flex items-end gap-2">
                        <label className="flex-1 text-xs">{t('above')}
                            <Input type="number" className="h-9 rounded-xl" required min={(tiers[i - 1]?.above || 0) + 1} max={Number.MAX_SAFE_INTEGER} step="1" value={tier.above || ''} onChange={e => update({ above: +e.target.value })} />
                        </label>
                        <Button className="rounded-xl" variant="ghost" type="button" onClick={() => setTiers(tiers.filter((_, j) => i !== j))}>{t('card.delete')}</Button>
                    </div>
                    <RateInputs value={tier} change={update} />
                </fieldset>;
            })}
            <Button className="rounded-xl" type="button" size="sm" variant="secondary" onClick={() => setTiers([...tiers, { ...seed, above: (tiers.at(-1)?.above ?? 0) + 200000 }])}>{t('addTier')}</Button>
        </RuleSection>
        <RuleSection title={t('channels')} icon={Network} count={channels.length}>
            <p className="text-xs text-muted-foreground">{t('channelHint')}</p>
            <PriceSelect className="w-full" label={t('addChannel')} value=""
                options={[...names].filter(([id]) => !channels.some(c => c.channel_id === id)).map(([id, name]) => ({ value: String(id), label: name + ' · #' + id }))}
                onChange={id => setChannels([...channels, { ...seed, channel_id: Number(id) }])} />
            {channels.map(row => <fieldset key={row.channel_id} className="price-reveal min-w-0 space-y-2 rounded-xl border p-3">
                <div className="flex items-center justify-between gap-2">
                    <span className="truncate">{names.get(row.channel_id)} · #{row.channel_id}</span>
                    <Button className="rounded-xl" type="button" variant="ghost" onClick={() => setChannels(channels.filter(c => c !== row))}>{t('card.delete')}</Button>
                </div>
                <RateInputs value={row} change={patch => setChannels(channels.map(c => c === row ? { ...c, ...patch } : c))} />
            </fieldset>)}
        </RuleSection>
        <RuleSection title={t('ttl')} icon={Clock3} count={[value.write_5m, value.write_1h].filter(rate => rate != null).length}>
            <p className="text-xs text-muted-foreground">{t('ttlHint')}</p>
            <div className="grid grid-cols-2 gap-2">
                {(['write_5m', 'write_1h'] as const).map(key => <label className="text-xs" key={key}>{t(key)}
                    <Input className="h-9 rounded-xl" type="number" min="0" step="any" placeholder={t('overlay.cacheWrite')} value={value[key] ?? ''}
                        onChange={e => change({ ...value, [key]: e.target.value === '' ? undefined : e.target.valueAsNumber })} />
                </label>)}
            </div>
        </RuleSection>
    </section>;
}
