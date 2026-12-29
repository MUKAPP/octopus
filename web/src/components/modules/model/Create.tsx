import { PriceSelect } from './PriceControls';
import { Currency } from './Currency';
import { convertPrices } from './price-currency';
import { Advanced } from './Advanced';
import type { PriceRules } from '@/api/model';
import { Estimate } from './Estimate';
import { useState } from 'react';
import { useCreateModel } from '@/api/model';
import { Input } from '@/components/ui/input';
import { Button } from '@/components/ui/button';
import { Field, FieldLabel, FieldGroup } from '@/components/ui/field';
import {
    MorphingDialogClose,
    MorphingDialogTitle,
    MorphingDialogDescription,
} from '@/components/ui/morphing-dialog';
import { useMorphingDialog } from '@/components/ui/morphing-dialog-context';
import { useTranslations } from 'use-intl';
import { toast } from '@/components/common/Toast';
import { PriceScheduleEditor } from './PriceScheduleEditor';
import { fromScheduleDraft, type PriceScheduleDraft } from './price-schedule';
import { usePriceDialogHeight } from './usePriceDialogHeight';

export function CreateDialogContent() {
    const { setIsOpen } = useMorphingDialog();
    const bodyRef = usePriceDialogHeight();
    const t = useTranslations('model.create');
    const pricing = useTranslations('model');
    const [source, setSource] = useState<'manual' | 'auto' | 'free'>('manual');
    const tToast = useTranslations('model.toast');
    const createModel = useCreateModel();
    const [schedule, setSchedule] = useState<PriceScheduleDraft | null>(null);

    const [formData, setFormData] = useState({
        name: '',
        input: '',
        output: '',
        cache_read: '',
        cache_write: '',
    });

    const [rules, setRules] = useState<PriceRules>({});
    const entered = {
        rules: source !== 'free' && Object.values(rules).some(v => v !== undefined) ? rules : undefined,
        name: formData.name.trim(),
        price_source: source,
        price_schedule: source === 'free' ? null : fromScheduleDraft(schedule),
        input: parseFloat(formData.input) || 0,
        output: parseFloat(formData.output) || 0,
        cache_read: parseFloat(formData.cache_read) || 0,
        cache_write: parseFloat(formData.cache_write) || 0,
    };

    const factor = entered.rules?.exchange?.per_usd || 1;
    const payload = convertPrices(entered, 1 / factor);
    const handleSubmit = (event: React.FormEvent<HTMLFormElement>) => {
        event.preventDefault();
        if (!formData.name.trim()) return;

        createModel.mutate(payload, {
            onSuccess: () => {
                setFormData({ name: '', input: '', output: '', cache_read: '', cache_write: '' });
                setSchedule(null);
                setRules({});
                setSource('manual');
                setIsOpen(false);
            },
            onError: (error) => {
                toast.error(tToast('createFailed'), { description: error.message });
            }
        });
    };

    return (
        <>
            <MorphingDialogTitle className="shrink-0">
                <header className="mb-4 flex items-center justify-between gap-3">
                    <h2 className="text-2xl font-bold text-card-foreground">{t('title')}</h2>
                    <MorphingDialogClose
                        className="relative right-0 top-0 shrink-0"
                        variants={{
                            initial: { opacity: 0, scale: 0.8 },
                            animate: { opacity: 1, scale: 1 },
                            exit: { opacity: 0, scale: 0.8 },
                        }}
                    />
                </header>
            </MorphingDialogTitle>
            <form onSubmit={handleSubmit} className="flex min-h-0 min-w-0 flex-1 flex-col">
                <MorphingDialogDescription className="scrollbar -mx-1 flex-1 min-h-0 min-w-0 overflow-y-auto overscroll-contain px-1 pt-1 pb-3">
                    <FieldGroup ref={bodyRef} className="gap-4">
                        <Field>
                            <FieldLabel htmlFor="model-name">{t('name')}</FieldLabel>
                            <Input
                                id="model-name"
                                value={formData.name}
                                onChange={(e) => setFormData({ ...formData, name: e.target.value })}
                                className="rounded-xl text-base sm:text-sm"
                                required
                            />
                        </Field>
                        <div className="flex items-center justify-between gap-2 text-sm">{pricing('source')}
                            <PriceSelect label={pricing('source')} value={source} onChange={next => setSource(next as typeof source)}
                                options={['manual', 'auto', 'free'].map(value => ({ value, label: pricing(value) }))} />
                        </div>
                        {source === 'free' && <p className="text-sm text-muted-foreground">{pricing('freeHint')}</p>}
                        {source !== 'free' && <Currency rules={rules} change={setRules} usd={source === 'auto' ? undefined : payload} />}
                        <fieldset disabled={source !== 'manual'} className={source === 'free' || source === 'auto' ? 'hidden' : 'grid grid-cols-1 gap-3 min-[360px]:grid-cols-2 sm:grid-cols-4'}>
                            <Field>
                                <FieldLabel htmlFor="model-input">{t('input')}</FieldLabel>
                                <Input
                                    id="model-input"
                                    type="number"
                                    step="any"
                                    min="0"
                                    value={formData.input}
                                    onChange={(e) => setFormData({ ...formData, input: e.target.value })}
                                    className="rounded-xl tabular-nums text-base sm:text-sm"
                                />
                            </Field>
                            <Field>
                                <FieldLabel htmlFor="model-output">{t('output')}</FieldLabel>
                                <Input
                                    id="model-output"
                                    type="number"
                                    step="any"
                                    min="0"
                                    value={formData.output}
                                    onChange={(e) => setFormData({ ...formData, output: e.target.value })}
                                    className="rounded-xl tabular-nums text-base sm:text-sm"
                                />
                            </Field>
                            <Field>
                                <FieldLabel htmlFor="model-cache-read">{t('cacheRead')}</FieldLabel>
                                <Input
                                    id="model-cache-read"
                                    type="number"
                                    step="any"
                                    min="0"
                                    value={formData.cache_read}
                                    onChange={(e) => setFormData({ ...formData, cache_read: e.target.value })}
                                    className="rounded-xl tabular-nums text-base sm:text-sm"
                                />
                            </Field>
                            <Field>
                                <FieldLabel htmlFor="model-cache-write">{t('cacheWrite')}</FieldLabel>
                                <Input
                                    id="model-cache-write"
                                    type="number"
                                    step="any"
                                    min="0"
                                    value={formData.cache_write}
                                    onChange={(e) => setFormData({ ...formData, cache_write: e.target.value })}
                                    className="rounded-xl tabular-nums text-base sm:text-sm"
                                />
                            </Field>
                        </fieldset>
                        {source !== 'free' && <PriceScheduleEditor value={schedule} onChange={setSchedule} basePrice={source === 'auto' ? { input: 0, output: 0, cache_read: 0, cache_write: 0 } : {
                            input: Number(formData.input) || 0, output: Number(formData.output) || 0,
                            cache_read: Number(formData.cache_read) || 0, cache_write: Number(formData.cache_write) || 0,
                        }} />}
                        {source !== 'free' && <Advanced value={rules} change={setRules} base={entered} />}
                        <Estimate model={payload} />
                    </FieldGroup>
                </MorphingDialogDescription>
                <div className="flex shrink-0 gap-2 border-t border-border/50 pt-4">
                    <Button
                        type="button"
                        variant="secondary"
                        disabled={createModel.isPending}
                        className="h-11 flex-1 rounded-xl"
                        onClick={() => setIsOpen(false)}
                    >
                        {t('cancel')}
                    </Button>
                    <Button
                        type="submit"
                        disabled={createModel.isPending || !formData.name.trim()}
                        className="h-11 flex-1 rounded-xl"
                    >
                        {createModel.isPending ? t('submitting') : t('submit')}
                    </Button>
                </div>
            </form>
        </>
    );
}
