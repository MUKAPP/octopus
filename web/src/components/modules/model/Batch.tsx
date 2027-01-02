import { PriceSelect } from './PriceControls';
import { useRef, useState } from 'react';
import { useVirtualizer } from '@tanstack/react-virtual';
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
    const [draft, setDraft] = useState<{ names: Set<string>; changes: PriceChange[] } | null>(null);
    // 选中范围变化后丢弃旧草稿，避免切回筛选时用新操作确认旧价格。
    if (draft && (draft.names.size !== selected.length || selected.some(row => !draft.names.has(row.name)))) {
        setDraft(null);
    }
    const preview = draft?.changes;
    const { data: channels } = useModelChannelList();
    const source = models.find(m => m.name === from);
    const requiresSource = action === 'copy' || action === 'template';
    const cleanup = action === 'cleanup';
    const prepare = () => {
        const used = new Set(channels?.map(c => c.name.trim().toLowerCase()));
        const changes: PriceChange[] = [];
        const names = new Set<string>();
        for (const row of selected) {
            names.add(row.name);
            if (cleanup && used.has(row.name)) continue;
            const after = proposal(row, action, Number(factor), source);
            if (after) changes.push({ name: row.name, before: row, after });
        }
        setDraft({ names, changes });
    };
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
            <BatchPreview changes={preview} cleanup={cleanup} />
        </>}
    </motion.div>;
}

function BatchPreview({ changes, cleanup }: { changes: PriceChange[]; cleanup: boolean }) {
    'use no memo';
    const t = useTranslations('model');
    const scrollRef = useRef<HTMLDivElement>(null);
    // eslint-disable-next-line react-hooks/incompatible-library -- 本组件已用 'use no memo' 隔离可变的虚拟列表实例。
    const virtualizer = useVirtualizer({
        count: changes.length,
        getScrollElement: () => scrollRef.current,
        estimateSize: () => 24,
        overscan: 4,
    });
    const rows = virtualizer.getVirtualItems();
    const describe = (m: LLMInfo) => [t(m.price_source ?? 'manual'), rateKeys.map(k => m[k]).join(' / '),
        ...(m.rules?.tiers ?? []).map(tier => '> ' + tier.above + ': ' + rateKeys.map(k => tier[k]).join('/')),
        ...(m.price_schedule?.rules ?? []).map(r => r.start + '–' + r.end + ' ' + (r.multiplier === undefined ? rateKeys.map(k => r[k]).join('/') : r.multiplier + '×'))].join(' · ');

    return <div className="rounded-xl bg-card p-3 text-xs tabular-nums">
        <p>{t('order')}</p>
        <div ref={scrollRef} className="scrollbar max-h-40 overflow-auto">
            <div style={{ minHeight: virtualizer.getTotalSize(), paddingTop: rows[0]?.start }}>
                {rows.map(row => {
                    const change = changes[row.index];
                    return <p key={change.name} data-index={row.index} ref={virtualizer.measureElement} className="break-words pt-2">
                        <strong>{change.name}</strong> · {describe(change.before)} → {cleanup ? t('card.delete') : describe(change.after)}
                    </p>;
                })}
            </div>
        </div>
    </div>;
}
