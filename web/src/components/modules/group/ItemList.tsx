import { useEffect, useId, useRef, useState } from 'react';
import { Layers, GripVertical, X, Trash2, ArrowUpFromLine, ArrowDownToLine } from 'lucide-react';
import {
    DragDropContext,
    Draggable,
    Droppable,
    type DraggableProvided,
    type DropResult,
} from '@hello-pangea/dnd';
import { motion, AnimatePresence, useReducedMotion } from 'motion/react';
import { cn } from '@/lib/utils';
import { getModelIcon } from '@/lib/model-icons';
import type { LLMChannel } from '@/api/model';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/animate-ui/components/animate/tooltip';
import { Button } from '@/components/ui/button';
import { useTranslations } from 'use-intl';
import { SPRING } from '@/lib/animations/fluid-transitions';

export interface SelectedMember extends LLMChannel {
    id: string;
    item_id?: number;
    weight?: number;
    rate_multiplier: number;
}

function reorderList<T>(list: T[], startIndex: number, endIndex: number): T[] {
    const result = [...list];
    const [removed] = result.splice(startIndex, 1);
    result.splice(endIndex, 0, removed);
    return result;
}

type MemberItemDnd = {
    innerRef: DraggableProvided['innerRef'];
    draggableProps: DraggableProvided['draggableProps'];
    dragHandleProps: DraggableProvided['dragHandleProps'];
};

function MemberItem({
    member,
    onRemove,
    onWeightChange,
    isRemoving,
    index,
    showWeight = false,
    showRate = false,
    showConfirmDelete = true,
    showReorderActions,
    isFirst,
    isLast,
    onMoveToTop,
    onMoveToBottom,
    layoutScope,
    dnd,
    isDragging,
}: {
    member: SelectedMember;
    onRemove: (id: string) => void;
    onWeightChange?: (id: string, weight: number) => void;
    isRemoving?: boolean;
    index: number;
    showWeight?: boolean;
    showRate?: boolean;
    showConfirmDelete?: boolean;
    showReorderActions: boolean;
    isFirst: boolean;
    isLast: boolean;
    onMoveToTop: () => void;
    onMoveToBottom: () => void;
    layoutScope?: string;
    isDragging: boolean;
    dnd: MemberItemDnd;
}) {
    const t = useTranslations('group');
    const shouldReduceMotion = useReducedMotion() ?? false;
    const { Icon: ModelIcon, className: iconClassName } = getModelIcon(member.name);
    const [confirmDelete, setConfirmDelete] = useState(false);
    const [weightDraft, setWeightDraft] = useState<string | null>(null);
    const isDisabled = member.enabled === false;

    return (
        <div
            // DnD libraries provide imperative refs/props; the hook lint rule (`react-hooks/refs`)
            // flags this pattern, but it's safe and required for correct drag behavior.
            // eslint-disable-next-line react-hooks/refs
            ref={dnd.innerRef}
            // eslint-disable-next-line react-hooks/refs
            {...dnd.draggableProps}
            className={cn('rounded-lg grid transition-[grid-template-rows] duration-200 motion-reduce:transition-none', isRemoving ? 'grid-rows-[0fr]' : 'grid-rows-[1fr]')}
            // eslint-disable-next-line react-hooks/refs
            style={{
                /* eslint-disable-next-line react-hooks/refs */
                ...(dnd.draggableProps?.style ?? {}),
                ...(isDragging ? { zIndex: 50, boxShadow: '0 8px 32px rgba(0,0,0,0.15)' } : null),
            }}
        >
            <div className={cn('flex flex-wrap items-center gap-2 rounded-lg bg-background border border-border/50 px-2.5 py-2 select-none transition-opacity duration-200 motion-reduce:transition-none relative overflow-hidden sm:flex-nowrap',
                isRemoving && 'opacity-0',
                isDisabled && 'opacity-60 grayscale'
            )}>
                <span className={cn( 'size-5 rounded-md text-xs font-bold grid place-items-center shrink-0',
                    isDisabled ? 'bg-muted text-muted-foreground' : 'bg-primary/10 text-primary'
                )}>
                    {index + 1}
                </span>

                <div
                    className={cn( 'p-0.5 rounded touch-none transition-colors',
                        isDisabled
                            ? 'cursor-grab active:cursor-grabbing hover:bg-muted/60'
                            : 'cursor-grab active:cursor-grabbing hover:bg-muted'
                    )}
                    // eslint-disable-next-line react-hooks/refs
                    {...dnd.dragHandleProps}
                >
                    <GripVertical className="size-3.5 text-muted-foreground" />
                </div>

                <span className={cn(isDisabled && 'opacity-70')}>
                    <ModelIcon aria-hidden="true" className={iconClassName} width={18} height={18} />
                </span>

                <div className="flex flex-col min-w-0 flex-1 basis-[calc(100%-5.5rem)] sm:basis-auto">
                    <Tooltip side="top" sideOffset={10} align="start">
                        <TooltipTrigger className={cn( 'text-sm font-medium truncate leading-tight',
                            isDisabled && 'text-muted-foreground'
                        )}>
                            {member.name}
                        </TooltipTrigger>
                        <TooltipContent key={member.name}>{member.name}</TooltipContent>
                    </Tooltip>
                    <span className="text-[10px] text-muted-foreground truncate leading-tight">{member.channel_name}</span>
                </div>

                {showRate && (
                    <span className="shrink-0 text-xs font-medium tabular-nums text-foreground">
                        ×{member.rate_multiplier ?? 1}
                    </span>
                )}

                {showWeight && (
                    <input
                        type="text"
                        inputMode="numeric"
                        aria-label={t('form.weight')}
                        value={weightDraft ?? String(member.weight ?? 1)}
                        onFocus={() => setWeightDraft(String(member.weight ?? 1))}
                        onChange={(e) => {
                            const raw = e.target.value;
                            if (!/^\d*$/.test(raw)) return;
                            setWeightDraft(raw);
                            const parsed = Number.parseInt(raw, 10);
                            if (Number.isFinite(parsed) && parsed >= 1) {
                                onWeightChange?.(member.id, parsed);
                            }
                        }}
                        onBlur={() => {
                            const parsed = Number.parseInt(weightDraft ?? '', 10);
                            const normalized = Number.isFinite(parsed) && parsed >= 1 ? parsed : Math.max(1, member.weight ?? 1);
                            setWeightDraft(null);
                            if (normalized !== member.weight) {
                                onWeightChange?.(member.id, normalized);
                            }
                        }}
                        className={cn( 'w-12 h-6 text-base sm:text-xs text-center tabular-nums rounded border border-border bg-muted/50 focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-primary',
                            isDisabled && 'text-muted-foreground'
                        )}
                    />
                )}

                {showReorderActions && (
                    <>
                        <Button
                            type="button"
                            variant="ghost"
                            size="icon-sm"
                            className="size-11 shrink-0 text-muted-foreground sm:size-7"
                            onClick={onMoveToTop}
                            disabled={isFirst || isRemoving || isDragging}
                            title={t('form.moveToTop')}
                            aria-label={t('form.moveToTop')}
                        >
                            <ArrowUpFromLine className="size-3.5" />
                        </Button>
                        <Button
                            type="button"
                            variant="ghost"
                            size="icon-sm"
                            className="size-11 shrink-0 text-muted-foreground sm:size-7"
                            onClick={onMoveToBottom}
                            disabled={isLast || isRemoving || isDragging}
                            title={t('form.moveToBottom')}
                            aria-label={t('form.moveToBottom')}
                        >
                            <ArrowDownToLine className="size-3.5" />
                        </Button>
                    </>
                )}

                {(!showConfirmDelete || !confirmDelete) && (
                    <motion.button
                        layoutId={shouldReduceMotion ? undefined : `delete-btn-member-${layoutScope ?? 'default'}-${member.id}`}
                        type="button"
                        aria-label={t('detail.actions.delete')}
                        onClick={() => showConfirmDelete ? setConfirmDelete(true) : onRemove(member.id)}
                        className="ml-auto inline-flex size-9 sm:ml-0 sm:size-6 shrink-0 items-center justify-center rounded hover:bg-destructive/10 hover:text-destructive transition-colors motion-reduce:transition-none focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
                        initial={false}
                        animate={{ opacity: 1, x: 0 }}
                        transition={shouldReduceMotion ? { duration: 0.12 } : { duration: 0.15 }}
                        style={{ pointerEvents: 'auto' }}
                    >
                        <X className="size-3" />
                    </motion.button>
                )}

                <AnimatePresence>
                    {showConfirmDelete && confirmDelete && (
                        <motion.div
                            layoutId={shouldReduceMotion ? undefined : `delete-btn-member-${layoutScope ?? 'default'}-${member.id}`}
                            className="absolute inset-0 flex items-center justify-center gap-2 bg-destructive p-1.5 rounded-lg"
                            transition={shouldReduceMotion ? { duration: 0.12 } : SPRING.morph}
                        >
                            <button
                                type="button"
                                aria-label={t('detail.actions.cancel')}
                                onClick={() => setConfirmDelete(false)}
                                className="focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring flex h-6 w-6 items-center justify-center rounded-md bg-destructive-foreground/20 text-destructive-foreground transition-[background-color,transform] motion-reduce:transition-none hover:bg-destructive-foreground/30 active:scale-95 motion-reduce:transform-none"
                            >
                                <X className="h-3 w-3" />
                            </button>
                            <button
                                type="button"
                                aria-label={t('detail.actions.confirmDelete')}
                                onClick={() => onRemove(member.id)}
                                className="focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring flex-1 h-6 flex items-center justify-center gap-1.5 rounded-md bg-destructive-foreground text-destructive text-xs font-semibold transition-[background-color,transform] motion-reduce:transition-none hover:bg-destructive-foreground/90 active:scale-[0.98] motion-reduce:transform-none"
                            >
                                <Trash2 className="h-3 w-3" />
                            </button>
                        </motion.div>
                    )}
                </AnimatePresence>
            </div>
        </div>
    );
}

export interface MemberListProps {
    members: SelectedMember[];
    onReorder: (members: SelectedMember[]) => void;
    onRemove: (id: string) => void;
    onWeightChange?: (id: string, weight: number) => void;
    /**
     * When true, auto-scroll the list to bottom when a *new visible* member appears
     * (i.e. a new member id is added). Useful in "editor" flows. Defaults to true.
     */
    autoScrollOnAdd?: boolean;
    onDragStart?: () => void;
    /**
     * Called only when a drop results in a different order (i.e. commit reorder).
     * Useful for persisting the new order.
     */
    onDrop?: (members: SelectedMember[]) => void;
    /**
     * Called whenever a drag ends (including cancel / same-index drop).
     * Useful for lifecycle cleanup (e.g. clearing "isDragging" flags).
     */
    onDragFinish?: () => void;
    removingIds?: Set<string>;
    showWeight?: boolean;
    showRate?: boolean;
    showReorderActions?: boolean;
    /**
     * When true, show a confirmation overlay before removing an item.
     * When false, clicking the delete button removes the item immediately.
     * Defaults to true.
     */
    showConfirmDelete?: boolean;
    layoutScope?: string;
}

export function MemberList({
    members,
    onReorder,
    onRemove,
    onWeightChange,
    autoScrollOnAdd = true,
    onDragStart,
    onDrop,
    onDragFinish,
    removingIds = new Set(),
    showWeight = false,
    showRate = false,
    showReorderActions = false,
    showConfirmDelete = true,
    layoutScope: externalLayoutScope,
}: MemberListProps) {
    const internalLayoutScope = useId();
    const layoutScope = externalLayoutScope ?? internalLayoutScope;

    const scrollContainerRef = useRef<HTMLDivElement | null>(null);
    const prevMemberCountRef = useRef<number>(0);
    const hasMountedRef = useRef(false);

    const visibleCount = members.filter((m) => !removingIds.has(m.id)).length;
    const isEmpty = visibleCount === 0;
    const t = useTranslations('group');

    useEffect(() => {
        // Skip the initial mount so we don't auto-scroll on first render / initial data load.
        if (!hasMountedRef.current) {
            hasMountedRef.current = true;
            prevMemberCountRef.current = members.length;
            return;
        }

        if (!autoScrollOnAdd) {
            prevMemberCountRef.current = members.length;
            return;
        }

        const hasNewMember = members.length > prevMemberCountRef.current;

        // Auto-scroll only when member count increases (i.e. added; not reorder / not "unhide").
        if (hasNewMember) {
            // Wait a tick for DOM/placeholder/layout to settle.
            requestAnimationFrame(() => {
                const el = scrollContainerRef.current;
                if (!el) return;
                // 系统开启「减少动态效果」时直接跳到目标位置，不做平滑滚动。
                const reduceMotion = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
                el.scrollTo({ top: el.scrollHeight, behavior: reduceMotion ? 'auto' : 'smooth' });
            });
        }

        prevMemberCountRef.current = members.length;
    }, [members.length, autoScrollOnAdd]);

    const handleDragEnd = (result: DropResult) => {
        try {
            const { destination, source } = result;
            if (!destination) return;
            if (destination.index === source.index) return;

            const next = reorderList(members, source.index, destination.index);
            onReorder(next);
            onDrop?.(next);
        } finally {
            // Ensure drag lifecycle always finishes, even when drop is canceled.
            onDragFinish?.();
        }
    };

    return (
        <div className="relative h-full min-h-0">
            <div
                className={cn(
                    'flex flex-col items-center justify-center gap-2 py-6 text-muted-foreground transition-opacity duration-200 ease-out motion-reduce:transition-none',
                    isEmpty ? 'min-h-28 opacity-100' : 'pointer-events-none hidden opacity-0'
                )}
            >
                <Layers className="size-10 opacity-40" aria-hidden="true" />
                <span className="text-sm">{t('card.empty')}</span>
            </div>

            <div
                className={cn(
                    'scrollbar overflow-y-auto transition-opacity duration-200 motion-reduce:transition-none',
                    isEmpty ? 'hidden opacity-0' : 'max-h-full opacity-100'
                )}
                ref={scrollContainerRef}
            >
                <DragDropContext
                    onDragStart={() => onDragStart?.()}
                    onDragEnd={handleDragEnd}
                >
                    <Droppable
                        droppableId={`members-${layoutScope}`}
                        renderClone={(draggableProvided, snapshot, rubric) => (
                            <MemberItem
                                member={members[rubric.source.index]}
                                onRemove={onRemove}
                                onWeightChange={onWeightChange}
                                isRemoving={false}
                                index={rubric.source.index}
                                showWeight={showWeight}
                                showRate={showRate}
                                showConfirmDelete={showConfirmDelete}
                                showReorderActions={showReorderActions}
                                isFirst={rubric.source.index === 0}
                                isLast={rubric.source.index === members.length - 1}
                                onMoveToTop={() => onReorder(reorderList(members, rubric.source.index, 0))}
                                onMoveToBottom={() => onReorder(reorderList(members, rubric.source.index, members.length - 1))}
                                layoutScope={layoutScope}
                                isDragging={snapshot.isDragging}
                                dnd={{
                                    innerRef: draggableProvided.innerRef,
                                    draggableProps: draggableProvided.draggableProps,
                                    dragHandleProps: draggableProvided.dragHandleProps,
                                }}
                            />
                        )}
                    >
                        {(droppableProvided) => (
                            <div
                                ref={droppableProvided.innerRef}
                                {...droppableProvided.droppableProps}
                                className="p-2 flex flex-col space-y-1.5"
                            >
                                {members.map((member, index) => (
                                    <Draggable
                                        key={member.id}
                                        draggableId={member.id}
                                        index={index}
                                        isDragDisabled={removingIds.has(member.id)}
                                    >
                                        {(draggableProvided, snapshot) => (
                                            <MemberItem
                                                member={member}
                                                onRemove={onRemove}
                                                onWeightChange={onWeightChange}
                                                isRemoving={removingIds.has(member.id)}
                                                index={index}
                                                showWeight={showWeight}
                                                showRate={showRate}
                                                showConfirmDelete={showConfirmDelete}
                                                showReorderActions={showReorderActions}
                                                isFirst={index === 0}
                                                isLast={index === members.length - 1}
                                                onMoveToTop={() => onReorder(reorderList(members, index, 0))}
                                                onMoveToBottom={() => onReorder(reorderList(members, index, members.length - 1))}
                                                layoutScope={layoutScope}
                                                isDragging={snapshot.isDragging}
                                                dnd={{
                                                    innerRef: draggableProvided.innerRef,
                                                    draggableProps: draggableProvided.draggableProps,
                                                    dragHandleProps: draggableProvided.dragHandleProps,
                                                }}
                                            />
                                        )}
                                    </Draggable>
                                ))}
                                {droppableProvided.placeholder}
                            </div>
                        )}
                    </Droppable>
                </DragDropContext>
            </div>
        </div>
    );
}
