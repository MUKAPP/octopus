import { Currency } from './Currency';
import { convertPrices, scaleRates } from './price-currency';
import { Advanced } from './Advanced';
import type { PriceRules } from '@/api/model';
import { Estimate } from './Estimate';
import { useId, useState } from 'react';
import { Copy, Loader2, Trash2, X } from 'lucide-react';
import { motion } from 'motion/react';
import { useTranslations } from 'use-intl';
import { useUpdateModel, type LLMInfo } from '@/api/model';
import { Button } from '@/components/ui/button';
import { Field, FieldGroup, FieldLabel } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import {
    MorphingDialogClose,
    MorphingDialogDescription,
    MorphingDialogTitle,
} from '@/components/ui/morphing-dialog';
import { useMorphingDialog } from '@/components/ui/morphing-dialog-context';
import { toast } from '@/components/common/Toast';
import { SPRING } from '@/lib/animations/fluid-transitions';
import { PriceScheduleEditor } from './PriceScheduleEditor';
import { fromScheduleDraft, toScheduleDraft, type PriceScheduleDraft } from './price-schedule';
import { usePriceDialogHeight } from './usePriceDialogHeight';

type ModelDeleteOverlayProps = {
    layoutId?: string;
    isPending: boolean;
    onCancel: () => void;
    onConfirm: () => void;
};

export function ModelDeleteOverlay({
    layoutId,
    isPending,
    onCancel,
    onConfirm,
}: ModelDeleteOverlayProps) {
    const t = useTranslations('model.overlay');
    return (
        <motion.div
            layoutId={layoutId}
            layoutDependency={true}
            className="absolute inset-0 flex items-center justify-center gap-3 bg-destructive p-4 rounded-3xl"
            transition={SPRING.morph}
        >
            <button
                type="button"
                onClick={onCancel}
                className="pressable focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring h-9 px-4 flex items-center justify-center gap-1.5 rounded-xl bg-destructive-foreground/20 text-destructive-foreground text-sm font-medium hover:bg-destructive-foreground/30"
            >
                <X className="size-4" />
                {t('cancel')}
            </button>
            <button
                type="button"
                onClick={onConfirm}
                disabled={isPending}
                className="pressable focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring h-9 px-4 flex items-center justify-center gap-1.5 rounded-xl bg-destructive-foreground text-destructive text-sm font-medium enabled:hover:bg-destructive-foreground/90 disabled:opacity-50 disabled:cursor-not-allowed"
            >
                {isPending ? (
                    <Loader2 className="size-4 animate-spin motion-reduce:animate-none" />
                ) : (
                    <Trash2 className="size-4" />
                )}
                {isPending ? t('deleting') : t('confirmDelete')}
            </button>
        </motion.div>
    );
}

function priceFields(price: LLMInfo) {
    return {
        input: String(price.input), output: String(price.output),
        cache_read: String(price.cache_read), cache_write: String(price.cache_write),
    };
}

export function ModelEditDialogContent({ model, models }: { model: LLMInfo; models: LLMInfo[] }) {
    const { setIsOpen } = useMorphingDialog();
    const bodyRef = usePriceDialogHeight();
    const t = useTranslations('model.overlay');
    const pricing = useTranslations('model');
    const [source, setSource] = useState<'manual' | 'auto' | 'free'>(model.price_source === 'missing' ? 'auto' : model.price_source ?? 'manual');
    const tToast = useTranslations('model.toast');
    const updateModel = useUpdateModel();
    const baseId = useId();

    const [initial] = useState(() => convertPrices(model, model.rules?.exchange?.per_usd ?? 1));
    const [editValues, setEditValues] = useState(() => priceFields(initial));
    const [copying, setCopying] = useState(false);
    const [schedule, setSchedule] = useState<PriceScheduleDraft | null>(() => toScheduleDraft(initial.price_schedule));

    const [rules, setRules] = useState<PriceRules>(initial.rules ?? {});
    const copyPrices = (from: LLMInfo, all: boolean) => {
        const copied = convertPrices(from, (all ? from.rules : rules)?.exchange?.per_usd ?? 1);
        setEditValues(priceFields(copied));
        if (all) {
            setSchedule(toScheduleDraft(copied.price_schedule));
            setRules(copied.rules ?? {});
        }
        setSource(all && from.price_source === 'free' ? 'free' : 'manual');
        setCopying(false);
    };
    const entered = {
        rules: source !== 'free' && Object.values(rules).some(v => v !== undefined) ? rules : undefined,
        name: model.name,
        price_source: source,
        price_schedule: source === 'free' ? null : fromScheduleDraft(schedule),
        input: parseFloat(editValues.input) || 0,
        output: parseFloat(editValues.output) || 0,
        cache_read: parseFloat(editValues.cache_read) || 0,
        cache_write: parseFloat(editValues.cache_write) || 0,
    };

    const factor = entered.rules?.exchange?.per_usd || 1;
    const payload = convertPrices(entered, 1 / factor);
    const preset = model.preset && scaleRates(model.preset, factor);
    const handleSubmit = (event: React.FormEvent<HTMLFormElement>) => {
        event.preventDefault();
        updateModel.mutate(payload, {
            onSuccess: () => {
                setIsOpen(false);
                toast.success(tToast('updated'));
            },
            onError: (error) => {
                toast.error(tToast('updateFailed'), { description: error.message });
            }
        });
    };

    return (
        <>
            <MorphingDialogTitle className="shrink-0">
                <header className="mb-3 grid grid-cols-[minmax(0,1fr)_auto] items-start gap-x-3 sm:grid-cols-[minmax(0,1fr)_auto_auto]">
                    <div className="min-w-0">
                        <h2 className="truncate text-2xl font-bold text-card-foreground">{model.name}</h2>
                        <p className={`mt-0.5 text-xs text-muted-foreground ${copying ? '' : 'hidden sm:block'}`}>{copying ? pricing('copyFrom') : t('subtitle')}</p>
                    </div>
                    {!copying && <Button type="button" size="sm" variant="ghost" disabled={updateModel.isPending}
                        className="-ml-2 row-start-2 justify-self-start gap-1 rounded-xl px-2 text-primary sm:row-start-1 sm:col-start-2 sm:ml-0" onClick={() => setCopying(true)}>
                        <Copy className="size-4" />{pricing('copyFrom')}
                    </Button>}
                    <MorphingDialogClose
                        className="relative right-0 top-0 col-start-[-2] row-start-1 shrink-0"
                        variants={{
                            initial: { opacity: 0, scale: 0.8 },
                            animate: { opacity: 1, scale: 1 },
                            exit: { opacity: 0, scale: 0.8 },
                        }}
                    />
                </header>
            </MorphingDialogTitle>
            {copying ? <CopyPrices bodyRef={bodyRef} models={models} target={model.name} rate={rules.exchange?.per_usd ?? 1}
                cancel={() => setCopying(false)} apply={copyPrices} /> :
            <form onSubmit={handleSubmit} className="price-reveal flex min-h-0 min-w-0 flex-1 flex-col">
                <MorphingDialogDescription className="scrollbar -mx-1 flex-1 min-h-0 min-w-0 overflow-y-auto overscroll-contain px-1 pt-1 pb-3">
                    <FieldGroup ref={bodyRef} className="gap-3">
                        <fieldset className="min-w-0">
                            <legend className="sr-only">{pricing('source')}</legend>
                            <div className="relative grid grid-cols-3 gap-1 rounded-2xl bg-muted p-1">
                                <span aria-hidden className={`pointer-events-none absolute inset-0 col-start-1 col-end-2 row-start-1 row-end-2 rounded-xl bg-card shadow-sm transition-transform duration-200 ease-emphasized motion-reduce:transition-none dark:bg-accent ${source === 'auto' ? 'translate-x-[calc(100%+0.25rem)]' : source === 'free' ? 'translate-x-[calc(200%+0.5rem)]' : ''}`} />
                                {(['manual', 'auto', 'free'] as const).map(mode => (
                                    <label key={mode} className="relative flex cursor-pointer">
                                        <input type="radio" name={`${baseId}-source`} className="peer sr-only" checked={source === mode} onChange={() => setSource(mode)} />
                                        <span className="flex min-h-10 w-full items-center justify-center rounded-xl px-1 text-center text-sm font-medium text-muted-foreground hover:text-foreground transition-colors duration-150 motion-reduce:transition-none peer-checked:text-primary dark:peer-checked:text-accent-foreground peer-focus-visible:ring-2 peer-focus-visible:ring-ring">
                                            {pricing(mode)}
                                        </span>
                                    </label>
                                ))}
                            </div>
                        </fieldset>
                        {source === 'free' && <p className="rounded-xl bg-muted/50 p-3 text-sm leading-relaxed">{pricing('freeHint')}</p>}
                        {source === 'auto' && !model.preset && <p className="text-xs text-muted-foreground">{pricing('noPreset')}</p>}
                        {source !== 'free' && <Currency rules={rules} change={setRules} usd={source === 'auto' ? model.preset : payload} />}
                        <fieldset disabled={source !== 'manual'} className={source === 'free' ? 'hidden' : 'grid grid-cols-1 gap-3 min-[360px]:grid-cols-2 sm:grid-cols-4'}>
                            <Field>
                                <FieldLabel htmlFor={`${baseId}-input`}>{t('input')}</FieldLabel>
                                <Input
                                    id={`${baseId}-input`}
                                    type="number"
                                    step="any"
                                    min="0"
                                    value={source === 'auto' ? preset?.input ?? 0 : editValues.input}
                                    onChange={(e) => setEditValues({ ...editValues, input: e.target.value })}
                                    className="rounded-xl tabular-nums text-base sm:text-sm"
                                />
                            </Field>
                            <Field>
                                <FieldLabel htmlFor={`${baseId}-output`}>{t('output')}</FieldLabel>
                                <Input
                                    id={`${baseId}-output`}
                                    type="number"
                                    step="any"
                                    min="0"
                                    value={source === 'auto' ? preset?.output ?? 0 : editValues.output}
                                    onChange={(e) => setEditValues({ ...editValues, output: e.target.value })}
                                    className="rounded-xl tabular-nums text-base sm:text-sm"
                                />
                            </Field>
                            <Field>
                                <FieldLabel htmlFor={`${baseId}-cache-read`}>{t('cacheRead')}</FieldLabel>
                                <Input
                                    id={`${baseId}-cache-read`}
                                    type="number"
                                    step="any"
                                    min="0"
                                    value={source === 'auto' ? preset?.cache_read ?? 0 : editValues.cache_read}
                                    onChange={(e) => setEditValues({ ...editValues, cache_read: e.target.value })}
                                    className="rounded-xl tabular-nums text-base sm:text-sm"
                                />
                            </Field>
                            <Field>
                                <FieldLabel htmlFor={`${baseId}-cache-write`}>{t('cacheWrite')}</FieldLabel>
                                <Input
                                    id={`${baseId}-cache-write`}
                                    type="number"
                                    step="any"
                                    min="0"
                                    value={source === 'auto' ? preset?.cache_write ?? 0 : editValues.cache_write}
                                    onChange={(e) => setEditValues({ ...editValues, cache_write: e.target.value })}
                                    className="rounded-xl tabular-nums text-base sm:text-sm"
                                />
                            </Field>
                        </fieldset>
                        {source !== 'free' && <PriceScheduleEditor
                            value={schedule}
                            onChange={setSchedule}
                            basePrice={source === 'auto' ? preset ?? { input: 0, output: 0, cache_read: 0, cache_write: 0 } : {
                                input: Number(editValues.input) || 0,
                                output: Number(editValues.output) || 0,
                                cache_read: Number(editValues.cache_read) || 0,
                                cache_write: Number(editValues.cache_write) || 0,
                            }}
                        />}
                        {source !== 'free' && <Advanced value={rules} change={setRules} base={source === 'auto' && preset ? preset : entered} />}
                        <Estimate model={payload} />
                    </FieldGroup>
                </MorphingDialogDescription>
                <div className="flex shrink-0 gap-2 border-t border-border/50 pt-4">
                    <Button
                        type="button"
                        variant="secondary"
                        disabled={updateModel.isPending}
                        className="h-11 flex-1 rounded-xl"
                        onClick={() => setIsOpen(false)}
                    >
                        {t('cancel')}
                    </Button>
                    <Button
                        type="submit"
                        disabled={updateModel.isPending}
                        className="h-11 flex-1 rounded-xl"
                    >
                        {updateModel.isPending ? t('saving') : t('save')}
                    </Button>
                </div>
            </form>}
        </>
    );
}

function CopyPrices({ bodyRef, models, target, rate, cancel, apply }: {
    bodyRef: React.Ref<HTMLDivElement>;
    models: LLMInfo[]; target: string; rate: number; cancel: () => void;
    apply: (from: LLMInfo, all: boolean) => void;
}) {
    const t = useTranslations('model');
    const [query, setQuery] = useState('');
    const [selected, setSelected] = useState('');
    const [all, setAll] = useState(false);
    const search = query.trim().toLowerCase();
    const matches = models.filter(m => m.name !== target && m.price_source !== 'missing' && m.name.toLowerCase().includes(search));
    const from = matches.find(m => m.name === selected);
    const invalidRate = !all && !(rate >= 1e-8 && rate <= 1e8);
    return <>
        <MorphingDialogDescription className="price-reveal scrollbar min-h-0 flex-1 overflow-y-auto overscroll-contain p-1 text-sm">
            <div ref={bodyRef} className="space-y-3">
                <Input className="rounded-xl" autoFocus type="search" placeholder={t('copySearch')} aria-label={t('copySearch')} value={query}
                    onChange={e => { setQuery(e.target.value); setSelected(''); }} />
                <fieldset className="min-w-0">
                    <legend className="sr-only">{t('choose')}</legend>
                    <div className="scrollbar max-h-48 overflow-y-auto overscroll-contain rounded-xl border">
                        {!matches.length && <p className="p-3 text-muted-foreground">{t('noResults')}</p>}
                        {matches.map(m => <label key={m.name} className="flex min-h-11 cursor-pointer items-center gap-2 px-3 py-2 transition-colors motion-reduce:transition-none hover:bg-muted has-checked:bg-primary/10">
                            <input type="radio" name="copy-source" className="accent-primary" checked={selected === m.name} onChange={() => setSelected(m.name)} />
                            <span className="min-w-0 flex-1 break-all">{m.name}</span>
                            <span className="text-xs text-muted-foreground">{t(m.price_source ?? 'manual')}</span>
                        </label>)}
                    </div>
                </fieldset>
                {[false, true].map(full => <label key={String(full)} className="flex cursor-pointer items-start gap-2">
                    <input type="radio" name="copy-scope" className="mt-1 accent-primary" checked={all === full} onChange={() => setAll(full)} />
                    <span className="font-medium">{t(full ? 'copyAll' : 'copyBase')}
                        <span className="mt-1 block text-xs font-normal leading-relaxed text-muted-foreground">{t(full ? 'copyAllHint' : 'copyBaseHint')}</span>
                    </span>
                </label>)}
                <p role="status" className="rounded-xl bg-muted/60 p-3 text-xs leading-relaxed">
                    {invalidRate ? t('copyRateHint') : all && from?.price_source === 'free' ? t('freeHint') : t('copyManualHint')}
                </p>
            </div>
        </MorphingDialogDescription>
        <div className="price-reveal mt-3 flex shrink-0 gap-2 border-t pt-4">
            <Button type="button" variant="secondary" className="h-11 flex-1 rounded-xl" onClick={cancel}>{t('overlay.cancel')}</Button>
            <Button type="button" className="h-11 flex-1 rounded-xl" disabled={!from || invalidRate} onClick={() => from && apply(from, all)}>{t('copyDraft')}</Button>
        </div>
    </>;
}
