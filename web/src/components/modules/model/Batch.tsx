import { PriceSelect } from './PriceControls';
import { useState } from 'react';
import { motion, useReducedMotion } from 'motion/react';
import { useTranslations } from 'use-intl';
import { rateKeys, useModelChannelList, usePriceBatch, type LLMInfo, type PriceChange } from '@/api/model';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { toast } from '@/components/common/Toast';
import { EASING, REDUCED_MOTION_TRANSITION } from '@/lib/animations/fluid-transitions';

const actions = ['scale', 'auto', 'free', 'copy', 'template', 'cleanup'] as const;
type Action = typeof actions[number];
const zero = { input: 0, output: 0, cache_read: 0, cache_write: 0 };

function proposal(row: LLMInfo, action: Action, factor: number, source?: LLMInfo): LLMInfo | null {
    const { name, input, output, cache_read, cache_write, price_schedule, rules, price_source } = row;
    const base = { name, input, output, cache_read, cache_write, price_schedule, rules, price_source };
    switch (action) {
        case 'free': return { name, ...zero, price_source: 'free' };
        case 'auto': return row.preset ? { ...row.preset, name, price_schedule, rules, price_source: 'auto' } : null;
        case 'copy': return source && name !== source.name ? {
            name, input: source.input, output: source.output, cache_read: source.cache_read,
            cache_write: source.cache_write, price_schedule, rules, price_source: 'manual',
        } : null;
        case 'template': return source?.price_schedule && name !== source.name && price_source !== 'free' && price_source !== 'missing'
            ? { ...base, price_schedule: source.price_schedule } : null;
        case 'cleanup': return price_source === 'missing' && !price_schedule && !rules ? base : null;
        case 'scale': {
            if (price_source === 'missing' || price_source === 'free') return null;
            for (const key of rateKeys) base[key] = Number((base[key] * factor).toPrecision(14));
            return { ...base, price_source: 'manual' };
        }
    }
}

export function Batch({ models, selected, visibleCount, selectAll, close }: {
    models: LLMInfo[]; selected: LLMInfo[]; visibleCount: number; selectAll: () => void; close: () => void;
}) {
    const t = useTranslations('model');
    const shouldReduceMotion = useReducedMotion() ?? false;
    const mutation = usePriceBatch();
    const [action, setAction] = useState<Action>('scale');
    const [factor, setFactor] = useState('1');
    const [from, setFrom] = useState('');
    const [draft, setDraft] = useState<{ names: string; changes: PriceChange[] } | null>(null);
    const names = JSON.stringify(selected.map(row => row.name).sort());
    const preview = draft?.names === names ? draft.changes : null;
    const { data: channels } = useModelChannelList();
    const source = models.find(m => m.name === from);
    const requiresSource = action === 'copy' || action === 'template';
    const cleanup = action === 'cleanup';
    const prepare = () => {
        const used = new Set(channels?.map(c => c.name.trim().toLowerCase()));
        const changes: PriceChange[] = [];
        for (const row of selected) {
            if (cleanup && used.has(row.name)) continue;
            const after = proposal(row, action, Number(factor), source);
            if (after) changes.push({ name: row.name, before: row, after });
        }
        setDraft({ names, changes });
    };
    const describe = (m: LLMInfo) => [t(m.price_source ?? 'manual'), rateKeys.map(k => m[k]).join(' / '),
        ...(m.rules?.tiers ?? []).map(tier => '> ' + tier.above + ': ' + rateKeys.map(k => tier[k]).join('/')),
        ...(m.price_schedule?.rules ?? []).map(r => r.start + '–' + r.end + ' ' + (r.multiplier === undefined ? rateKeys.map(k => r[k]).join('/') : r.multiplier + '×'))].join(' · ');
    return <motion.div
        initial={shouldReduceMotion ? { opacity: 0 } : { opacity: 0, y: -6 }}
        animate={shouldReduceMotion ? { opacity: 1 } : { opacity: 1, y: 0 }}
        transition={shouldReduceMotion ? REDUCED_MOTION_TRANSITION : { duration: 0.18, ease: EASING.easeOutCubic }}
        className="mb-3 space-y-3 rounded-2xl border border-primary/20 bg-primary/5 p-3 text-sm"
    >
        {!preview ? <div className="flex flex-wrap items-center gap-2">
            <span className="font-medium tabular-nums" role="status">{t('selectedCount', { count: selected.length, total: visibleCount })}</span>
            <Button variant="outline" size="sm" disabled={!visibleCount} onClick={selectAll}>{t(selected.length && selected.length === visibleCount ? 'deselect' : 'allVisible')}</Button>
            <PriceSelect label={t('batch')} value={action} onChange={next => { setAction(next as Action); setFrom(''); }}
                options={actions.map(value => ({ value, label: t(value) }))} />
            {action === 'scale' && <Input type="number" min="0" step="any" aria-label={t('scale')} className="h-9 w-24" value={factor} onChange={e => setFactor(e.target.value)} />}
            {requiresSource && <PriceSelect label={t('choose')} value={from} onChange={setFrom}
                options={models.filter(m => action === 'template' ? m.price_schedule : m.price_source !== 'missing').map(m => ({ value: m.name, label: m.name }))} />}
            <Button size="sm" disabled={!selected.length || (requiresSource && !source) || (cleanup && !channels) || (action === 'scale' && (!factor || +factor < 0 || !Number.isFinite(+factor)))} onClick={prepare}>{t('preview')}</Button>
        </div> : <>
            <div className="flex flex-wrap items-center gap-2">
                <strong>{t(action)}</strong><span>{t('skip', { count: Math.max(0, selected.length - preview.length) })}</span>
                <Button size="sm" variant="secondary" disabled={mutation.isPending} onClick={() => setDraft(null)}>{t('overlay.cancel')}</Button>
                <Button size="sm" disabled={!preview.length || mutation.isPending} onClick={() => mutation.mutate({ changes: preview, cleanup }, {
                    onSuccess: () => { toast.success(t('toast.updated')); close(); },
                    onError: error => toast.error(t('toast.updateFailed'), { description: error.message }),
                })}>{t('confirm', { count: preview.length })}</Button>
            </div>
            <div className="scrollbar max-h-48 space-y-2 overflow-auto rounded-xl bg-card p-3 text-xs tabular-nums">
                <p>{t('order')}</p>
                {preview.map(c => <p key={c.name} className="break-words"><strong>{c.name}</strong> · {describe(c.before)} → {cleanup ? t('card.delete') : describe(c.after)}</p>)}
            </div>
        </>}
    </motion.div>;
}
