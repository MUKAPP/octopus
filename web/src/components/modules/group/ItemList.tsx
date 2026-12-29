import { useEffect, useId, useRef, useState } from 'react';
import { ExtensionRegion, ExtensionSlot } from '@/extensions/boundary';
import { Layers, GripVertical, X, Trash2, ArrowUpFromLine, ArrowDownToLine } from 'lucide-react';
import {
    DragDropContext,
    Draggable,
    Droppable,
    useKeyboardSensor,
    useMouseSensor,
    type DraggableProvided,
    type DropResult,
    type FluidDragActions,
    type PreDragActions,
    type SensorAPI,
} from '@hello-pangea/dnd';
import { motion, AnimatePresence, useReducedMotion } from 'motion/react';
import { cn } from '@/lib/utils';
import { getModelIcon } from '@/lib/model-icons';
import type { LLMChannel } from '@/api/model';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/animate-ui/components/animate/tooltip';
import { Button } from '@/components/ui/button';
import { useTranslations } from 'use-intl';
import { useSharedMorph } from '@/hooks/use-shared-morph';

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

const TOUCH_SCROLL_CANCEL_PX = 6;
const TOUCH_LONG_PRESS_MS = 180;

/**
 * 面向独立拖拽手柄的长按触控 Sensor：
 * 1. 按下时不立即 preventDefault()，让经过手柄的普通纵向滑动仍可原生滚动；
 *    若在 180ms 长按期内移动达到阈值或发生滚动，则立即放弃拖拽并交给原生滚动。
 * 2. @hello-pangea/dnd 内置 useTouchSensor 把 touchmove/touchend 绑在 window 上；
 *    配合 Droppable 的 renderClone 使用时，起拖瞬间原 Draggable 会被卸载，
 *    后续发往原 touchstart target 的事件无法再冒泡到 window，导致浮层僵住、页面滚动。
 *    这里将 touchmove/touchend/touchcancel 直接绑到原始 event.target，保证离屏后仍可持续接收事件。
 */
function useHandleTouchSensor(api: SensorAPI) {
    useEffect(() => {
        type Phase =
            | { type: 'IDLE' }
            | {
                type: 'PENDING';
                actions: PreDragActions;
                point: { x: number; y: number };
                timerId: number;
            }
            | { type: 'DRAGGING'; actions: FluidDragActions };

        let phase: Phase = { type: 'IDLE' };
        let unbindActive: (() => void) | null = null;

        const reset = () => {
            if (phase.type === 'PENDING') {
                window.clearTimeout(phase.timerId);
            }
            phase = { type: 'IDLE' };
            if (unbindActive) {
                unbindActive();
                unbindActive = null;
            }
        };

        const cancel = () => {
            const current = phase;
            reset();
            if (current.type === 'DRAGGING') {
                current.actions.cancel();
            } else if (current.type === 'PENDING') {
                current.actions.abort();
            }
        };

        const lift = () => {
            if (phase.type !== 'PENDING') return;
            window.clearTimeout(phase.timerId);
            const { actions, point } = phase;
            const fluid = actions.fluidLift(point);
            phase = { type: 'DRAGGING', actions: fluid };
            try {
                navigator.vibrate?.(10);
            } catch {
                // ignore unsupported vibrate environments
            }
        };

        const onScrollPending = () => {
            if (phase.type === 'PENDING') {
                cancel();
            }
        };

        const onTouchMove = (event: Event) => {
            const touchEvent = event as TouchEvent;
            const touch = touchEvent.touches[0];
            if (!touch) {
                cancel();
                return;
            }
            const nextPoint = { x: touch.clientX, y: touch.clientY };
            if (phase.type === 'PENDING') {
                const dx = nextPoint.x - phase.point.x;
                const dy = nextPoint.y - phase.point.y;
                if (Math.hypot(dx, dy) >= TOUCH_SCROLL_CANCEL_PX) {
                    cancel();
                }
                return;
            }
            if (phase.type === 'DRAGGING') {
                if (!touchEvent.cancelable) {
                    cancel();
                    return;
                }
                touchEvent.preventDefault();
                phase.actions.move(nextPoint);
            }
        };

        const onTouchEnd = (event: Event) => {
            const touchEvent = event as TouchEvent;
            if (phase.type === 'DRAGGING') {
                if (touchEvent.cancelable) {
                    touchEvent.preventDefault();
                }
                const { actions } = phase;
                reset();
                actions.drop();
                return;
            }
            if (phase.type === 'PENDING') {
                cancel();
            }
        };

        const onTouchCancel = () => cancel();
        const onContextMenu = (event: Event) => {
            if (phase.type !== 'IDLE') event.preventDefault();
        };

        const onTouchStart = (event: TouchEvent) => {
            if (event.defaultPrevented || event.touches.length !== 1 || phase.type !== 'IDLE') return;
            const target = event.target;
            if (!(target instanceof EventTarget)) return;
            const draggableId = api.findClosestDraggableId(event);
            if (!draggableId) return;

            const actions = api.tryGetLock(draggableId, reset, { sourceEvent: event });
            if (!actions) return;

            const touch = event.touches[0];
            const point = { x: touch.clientX, y: touch.clientY };
            const timerId = window.setTimeout(lift, TOUCH_LONG_PRESS_MS);
            phase = { type: 'PENDING', actions, point, timerId };

            const targetOptions: AddEventListenerOptions = { passive: false };
            target.addEventListener('touchmove', onTouchMove, targetOptions);
            target.addEventListener('touchend', onTouchEnd, targetOptions);
            target.addEventListener('touchcancel', onTouchCancel, targetOptions);
            window.addEventListener('scroll', onScrollPending, { capture: true, passive: true });
            window.addEventListener('contextmenu', onContextMenu, { capture: true, passive: false });
            window.addEventListener('orientationchange', onTouchCancel);
            window.addEventListener('resize', onTouchCancel);

            unbindActive = () => {
                target.removeEventListener('touchmove', onTouchMove, targetOptions);
                target.removeEventListener('touchend', onTouchEnd, targetOptions);
                target.removeEventListener('touchcancel', onTouchCancel, targetOptions);
                window.removeEventListener('scroll', onScrollPending, { capture: true });
                window.removeEventListener('contextmenu', onContextMenu, { capture: true });
                window.removeEventListener('orientationchange', onTouchCancel);
                window.removeEventListener('resize', onTouchCancel);
            };
        };

        const captureOptions: AddEventListenerOptions = { capture: true, passive: false };
        window.addEventListener('touchstart', onTouchStart, captureOptions);

        return () => {
            window.removeEventListener('touchstart', onTouchStart, captureOptions);
            cancel();
        };
    }, [api]);
}

const MEMBER_DND_SENSORS = [useMouseSensor, useKeyboardSensor, useHandleTouchSensor];

type MemberItemDnd = {
    innerRef: DraggableProvided['innerRef'];
    draggableProps: DraggableProvided['draggableProps'];
    dragHandleProps: DraggableProvided['dragHandleProps'];
};

function MemberItem({
    groupId,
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
    dnd,
    isDragging,
}: {
    groupId?: number;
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
    isDragging: boolean;
    dnd: MemberItemDnd;
}) {
    const t = useTranslations('group');
    const { Icon: ModelIcon, className: iconClassName } = getModelIcon(member.name);
    const [confirmDelete, setConfirmDelete] = useState(false);
    const [weightDraft, setWeightDraft] = useState<string | null>(null);
    const deleteMorph = useSharedMorph(confirmDelete, showConfirmDelete);
    const isDisabled = member.enabled === false;
    const context = {
        member, index, groupId,
        onWeightChange: showWeight && onWeightChange && !isDragging && !isRemoving ? (weight: number) => {
            if (Number.isSafeInteger(weight) && weight > 0) onWeightChange(member.id, weight);
        } : undefined,
    };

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
                ...(isDragging ? { zIndex: 70, boxShadow: '0 8px 32px rgba(0,0,0,0.15)' } : null),
            }}
        >
            <div className={cn('flex items-center gap-1.5 sm:gap-2 rounded-lg bg-background border border-border/50 px-2 sm:px-2.5 py-2 select-none transition-[opacity,transform,border-color,box-shadow] duration-150 motion-reduce:transition-none relative overflow-hidden',
                isRemoving && 'opacity-0',
                isDisabled && 'opacity-60 grayscale',
                isDragging && 'border-primary/50 ring-2 ring-primary/25 scale-[1.02] motion-reduce:scale-100'
            )}>
                <span className={cn( 'size-5 rounded-md text-xs font-bold grid place-items-center shrink-0',
                    isDisabled ? 'bg-muted text-muted-foreground' : 'bg-primary/10 text-primary'
                )}>
                    {index + 1}
                </span>

                <div
                    className={cn( 'flex size-8 -my-1 -ml-1 sm:size-6 sm:my-0 sm:ml-0 shrink-0 items-center justify-center rounded-md select-none [-webkit-touch-callout:none] transition-colors',
                        isDisabled
                            ? 'cursor-grab active:cursor-grabbing hover:bg-muted/60'
                            : 'cursor-grab active:cursor-grabbing hover:bg-muted'
                    )}
                    // eslint-disable-next-line react-hooks/refs
                    {...dnd.dragHandleProps}
                >
                    <GripVertical className="size-4 sm:size-3.5 text-muted-foreground" />
                </div>

                <div className="flex min-w-0 flex-1 flex-col gap-1 [overflow-wrap:anywhere]">
                    <ExtensionRegion id="core.group.member.model" instanceId={String(member.item_id ?? member.id)} context={context}>
                        <div className="flex min-w-0 items-center gap-1.5 sm:gap-2">
                            <span className={cn('shrink-0', isDisabled && 'opacity-70')}>
                                <ModelIcon aria-hidden="true" className={iconClassName} width={18} height={18} />
                            </span>

                            <div className="flex flex-col min-w-0 flex-1">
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
                        </div>
                    </ExtensionRegion>
                    <ExtensionSlot id="group.member.actions" context={context} className="flex min-w-0 flex-wrap items-center gap-1" />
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
                            className="size-8 shrink-0 text-muted-foreground sm:size-7"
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
                            className="size-8 shrink-0 text-muted-foreground sm:size-7"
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
                        {...deleteMorph}
                        type="button"
                        aria-label={t('detail.actions.delete')}
                        onClick={() => showConfirmDelete ? setConfirmDelete(true) : onRemove(member.id)}
                        className="inline-flex size-7 sm:size-6 shrink-0 items-center justify-center rounded hover:bg-destructive/10 hover:text-destructive transition-colors motion-reduce:transition-none focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
                        style={{ pointerEvents: 'auto' }}
                    >
                        <X className="size-3" />
                    </motion.button>
                )}

                <AnimatePresence>
                    {showConfirmDelete && confirmDelete && (
                        <motion.div
                            {...deleteMorph}
                            className="absolute inset-0 flex items-center justify-center gap-2 bg-destructive p-1.5 rounded-lg"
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
    groupId?: number;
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
    groupId,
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
    const shouldReduceMotion = useReducedMotion() ?? false;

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
                el.scrollTo({ top: el.scrollHeight, behavior: shouldReduceMotion ? 'auto' : 'smooth' });
            });
        }

        prevMemberCountRef.current = members.length;
    }, [members.length, autoScrollOnAdd, shouldReduceMotion]);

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
                    isEmpty ? 'h-full min-h-36 opacity-100' : 'pointer-events-none hidden opacity-0'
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
                    enableDefaultSensors={false}
                    sensors={MEMBER_DND_SENSORS}
                    onDragStart={() => onDragStart?.()}
                    onDragEnd={handleDragEnd}
                >
                    <Droppable
                        droppableId={`members-${layoutScope}`}
                        renderClone={(draggableProvided, snapshot, rubric) => (
                            <MemberItem
                                groupId={groupId}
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
                                                groupId={groupId}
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
