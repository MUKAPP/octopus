import { memo, useMemo, useState } from 'react';
import { ExtensionRegion, ExtensionSlot } from '@/extensions/boundary';
import { useMorphingDialog } from '@/components/ui/morphing-dialog-context';
import { Pencil, Trash2, Clock } from 'lucide-react';
import { motion, AnimatePresence } from 'motion/react';
import { useLocale, useTranslations } from 'use-intl';
import { useSharedMorph } from '@/hooks/use-shared-morph';
import { rateKeys, useDeleteModel, type LLMInfo } from '@/api/model';
import { getModelIcon } from '@/lib/model-icons';
import { toast } from '@/components/common/Toast';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/animate-ui/components/animate/tooltip';
import {
    MorphingDialog,
    MorphingDialogContainer,
    MorphingDialogContent,
    MorphingDialogTrigger,
} from '@/components/ui/morphing-dialog';
import { ModelDeleteOverlay, ModelEditDialogContent } from './ItemOverlays';
import { cn } from '@/lib/utils';

interface ModelItemProps {
    model: LLMInfo;
    models: LLMInfo[];
    layout?: 'grid' | 'list';
    wide: boolean;
    selected?: boolean;
    toggle?: () => void;
}

function ModelRowActions({ model, layout }: Pick<ModelItemProps, 'model' | 'layout'>) {
    const { setIsOpen } = useMorphingDialog();
    return <ExtensionSlot id="model.row.actions" className="flex min-w-0 flex-wrap items-center gap-1"
        context={{ model, active: model.active ?? model, layout, openEditor: () => setIsOpen(true) }} />;
}

function formatModelPrice(price: number, locale: string): string {
    if (!Number.isFinite(price)) return '—';
    const abs = Math.abs(price);
    const maximumFractionDigits = abs > 0 && abs < 0.01 ? 6 : 4;
    return price.toLocaleString(locale, {
        minimumFractionDigits: 2,
        maximumFractionDigits,
    });
}

export const ModelItem = memo(function ModelItem({ model, models, layout = 'grid', wide, selected, toggle }: ModelItemProps) {
    const t = useTranslations('model');
    const locale = useLocale();
    const isListLayout = layout === 'list' && wide;
    const [confirmDelete, setConfirmDelete] = useState(false);
    const deleteMorph = useSharedMorph(confirmDelete);
    const deleteModel = useDeleteModel();

    const { Icon: ModelIcon, className: iconClassName } = useMemo(() => getModelIcon(model.name), [model.name]);
    const active = model.active ?? model;
    const row = { model, active, layout };
    const ruleCount = model.price_schedule?.rules.length ?? 0;

    const source = model.price_source ?? 'manual';
    const unpriced = source === 'missing' && !ruleCount;
    const labels = ['input', 'output', 'cacheRead', 'cacheWrite'];

    const handleDeleteClick = () => {
        setConfirmDelete(true);
    };
    const handleCancelDelete = () => setConfirmDelete(false);
    const handleConfirmDelete = () => {
        deleteModel.mutate(model.name, {
            onSuccess: () => {
                setConfirmDelete(false);
                toast.success(t('toast.deleted'));
            },
            onError: (error) => {
                setConfirmDelete(false);
                toast.error(t('toast.deleteFailed'), { description: error.message });
            }
        });
    };

    return (
        <MorphingDialog>
            <article
                className={cn(
                    '@container relative flex h-full min-w-0 flex-wrap content-start items-center gap-x-3 gap-y-3 rounded-3xl border bg-card p-4 transition-colors motion-reduce:transition-none',
                    selected ? 'border-primary bg-primary/5' : 'border-border hover:border-foreground/25',
                    isListLayout && 'lg:flex-nowrap lg:py-3',
                    confirmDelete && 'z-50'
                )}
            >
                {toggle && <label className="flex cursor-pointer items-center after:absolute after:inset-0 after:z-10 after:rounded-3xl after:transition-colors motion-reduce:after:transition-none hover:after:bg-primary/5 active:after:bg-primary/10">
                    <input type="checkbox" className="size-4 accent-primary" aria-label={model.name} checked={selected} onChange={toggle} />
                </label>}
                <ModelIcon aria-hidden="true" className={cn('shrink-0', iconClassName)} width={40} height={40} />
                <div className={cn('min-w-0 flex-1', isListLayout && 'lg:grid lg:grid-cols-[minmax(0,1fr)_repeat(4,15%)] lg:items-center')}>
                    <div className="min-w-0 space-y-1.5">
                        <Tooltip side="top" sideOffset={8} align="start">
                            <TooltipTrigger asChild>
                                <h3 className="truncate text-[15px] font-semibold leading-tight text-card-foreground">{model.name}</h3>
                            </TooltipTrigger>
                            <TooltipContent>{model.name}</TooltipContent>
                        </Tooltip>
                        <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-muted-foreground">
                            <span className={cn('inline-flex items-center gap-1 rounded-md px-1.5 py-0.5 font-medium', {
                                auto: 'bg-sky-500/10 text-sky-700 dark:text-sky-300',
                                manual: 'bg-muted text-foreground/80',
                                missing: 'bg-amber-500/10 text-amber-700 dark:text-amber-400',
                                free: 'bg-emerald-500/10 text-emerald-700 dark:text-emerald-400',
                            }[source])}>{t(source)}</span>
                            {!!model.rules?.tiers?.length && <span>{t('tiers')}</span>}
                            {!!model.rules?.channels?.length && <span>{t('channels')}</span>}
                            {ruleCount > 0 && <span title={model.price_schedule?.timezone} className="inline-flex items-center gap-1">
                                <Clock className="size-3" />{t('current', { count: ruleCount })}
                            </span>}
                        </div>
                        {!toggle && <ModelRowActions model={model} layout={layout} />}
                    </div>
                    {isListLayout && rateKeys.map(rateKey => (
                        <ExtensionRegion key={rateKey} id="core.model.rate" instanceId={rateKey} context={{ ...row, rateKey, price: unpriced ? null : active[rateKey] }}
                            className="hidden text-right text-sm font-medium tabular-nums [overflow-wrap:anywhere] lg:block">
                            {unpriced ? '—' : '$' + formatModelPrice(active[rateKey], locale)}
                        </ExtensionRegion>
                    ))}
                </div>
                {!toggle && <div className={cn('flex shrink-0 items-center gap-1', confirmDelete && 'invisible pointer-events-none')}>
                    <Tooltip side="top" sideOffset={8} align="center">
                        <TooltipTrigger>
                            <MorphingDialogTrigger
                                ariaLabel={t('card.edit')}
                                className="pressable h-9 w-9 flex items-center justify-center rounded-lg bg-muted/60 text-muted-foreground hover:bg-muted hover:text-foreground focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
                            >
                                <Pencil className="size-4" aria-hidden="true" />
                            </MorphingDialogTrigger>
                        </TooltipTrigger>
                        <TooltipContent>{t('card.edit')}</TooltipContent>
                    </Tooltip>

                    {confirmDelete ? <span className="size-9" /> : (
                        <Tooltip side="top" sideOffset={8} align="center">
                            <TooltipTrigger asChild>
                                <motion.button
                                    {...deleteMorph}
                                    type="button"
                                    onClick={handleDeleteClick}
                                    className="pressable h-9 w-9 flex items-center justify-center rounded-lg bg-muted/60 text-muted-foreground hover:bg-destructive/10 hover:text-destructive focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
                                    aria-label={t('card.delete')}
                                >
                                    <Trash2 className="size-4" aria-hidden="true" />
                                </motion.button>
                            </TooltipTrigger>
                            <TooltipContent>{t('card.delete')}</TooltipContent>
                        </Tooltip>
                    )}
                </div>}
                {!isListLayout && (
                    <div className="w-full self-end border-t border-border/60 pt-3">
                        {unpriced ? <p className="text-sm text-muted-foreground">{t('noPreset')}</p> : (
                            <dl className="grid grid-cols-2 gap-x-3 gap-y-2 @min-[360px]:grid-cols-4">
                                {rateKeys.map((rateKey, i) => (
                                    <ExtensionRegion key={rateKey} id="core.model.rate" instanceId={rateKey} context={{ ...row, rateKey, price: active[rateKey] }}>
                                        <div className="min-w-0">
                                            <dt className="text-xs text-muted-foreground">{t('overlay.' + labels[i])}</dt>
                                            <dd className="mt-0.5 text-sm font-semibold tabular-nums [overflow-wrap:anywhere]">{'$' + formatModelPrice(active[rateKey], locale)}</dd>
                                        </div>
                                    </ExtensionRegion>
                                ))}
                            </dl>
                        )}
                    </div>
                )}
                <AnimatePresence>
                    {confirmDelete && (
                        <ModelDeleteOverlay
                            layoutId={deleteMorph.layoutId}
                            isPending={deleteModel.isPending}
                            onCancel={handleCancelDelete}
                            onConfirm={handleConfirmDelete}
                        />
                    )}
                </AnimatePresence>
            </article>

            <MorphingDialogContainer>
                <MorphingDialogContent
                    dismissOnClickOutside={false}
                    className="flex min-h-0 min-w-0 w-(--overlay-width) max-w-full max-h-(--overlay-height) flex-col overflow-hidden rounded-3xl bg-card px-4 py-5 text-card-foreground sm:px-6 md:max-w-[624px]"
                >
                    <ModelEditDialogContent model={model} models={models} />
                </MorphingDialogContent>
            </MorphingDialogContainer>
        </MorphingDialog>
    );
});
