import * as React from 'react';
import {
  motion,
  useReducedMotion,
  type Transition,
  type HTMLMotionProps,
} from 'motion/react';
import {
  useFloating,
  autoUpdate,
  offset as floatingOffset,
  flip,
  shift,
  arrow as floatingArrow,
  FloatingPortal,
  FloatingArrow,
  type UseFloatingReturn,
} from '@floating-ui/react';

import { getStrictContext } from '@/lib/get-strict-context';
import { safeAreaCollisionPadding, useSafeAreaInsets } from '@/hooks/use-safe-area-insets';
import { Slot, type WithAsChild } from '@/components/animate-ui/primitives/animate/slot';

const HOVER_FINE_QUERY = '(hover: hover) and (pointer: fine)';

function canHover(): boolean {
  return typeof window !== 'undefined' && window.matchMedia(HOVER_FINE_QUERY).matches;
}

function transformOriginFromSide(side: Side): string {
  if (side === 'top') return 'bottom center';
  if (side === 'bottom') return 'top center';
  if (side === 'left') return 'right center';
  return 'left center';
}

type Side = 'top' | 'bottom' | 'left' | 'right';
type Align = 'start' | 'center' | 'end';

type TooltipData = {
  contentProps: HTMLMotionProps<'div'>;
  contentAsChild: boolean;
  rect: DOMRect;
  side: Side;
  sideOffset: number;
  align: Align;
  alignOffset: number;
  id: string;
};

type GlobalTooltipContextType = {
  showTooltip: (data: TooltipData) => void;
  updateTooltip: (id: string, contentProps: HTMLMotionProps<'div'>, contentAsChild: boolean) => void;
  hideTooltip: () => void;
  hideImmediate: () => void;
  currentTooltip: TooltipData | null;
  instant: boolean;
  transition: Transition;
  globalId: string;
  setReferenceEl: (el: HTMLElement | null) => void;
  referenceElRef: React.RefObject<HTMLElement | null>;
};

const [GlobalTooltipProvider, useGlobalTooltip] =
  getStrictContext<GlobalTooltipContextType>('GlobalTooltipProvider');

type TooltipContextType = {
  props: HTMLMotionProps<'div'>;
  setProps: React.Dispatch<React.SetStateAction<HTMLMotionProps<'div'>>>;
  asChild: boolean;
  setAsChild: React.Dispatch<React.SetStateAction<boolean>>;
  side: Side;
  sideOffset: number;
  align: Align;
  alignOffset: number;
  id: string;
};

const [LocalTooltipProvider, useTooltip] = getStrictContext<TooltipContextType>( 'LocalTooltipProvider',
);

type TooltipPosition = { x: number; y: number };

function getResolvedSide(placement: Side | `${Side}-${Align}`) {
  if (placement.includes('-')) {
    return placement.split('-')[0] as Side;
  }
  return placement as Side;
}

function initialFromSide(side: Side): Partial<Record<'x' | 'y', number>> {
  if (side === 'top') return { y: 15 };
  if (side === 'bottom') return { y: -15 };
  if (side === 'left') return { x: 15 };
  return { x: -15 };
}

type TooltipProviderProps = {
  children: React.ReactNode;
  id?: string;
  openDelay?: number;
  closeDelay?: number;
  transition?: Transition;
};

function TooltipProvider({
  children,
  id,
  openDelay = 700,
  closeDelay = 300,
  transition = { type: 'tween', duration: 0.16, ease: [0.16, 1, 0.3, 1] },
}: TooltipProviderProps) {
  const globalId = React.useId();
  const [currentTooltip, setCurrentTooltip] =
    React.useState<TooltipData | null>(null);
  const [instant, setInstant] = React.useState(false);
  const timeoutRef = React.useRef<number | null>(null);
  const lastCloseTimeRef = React.useRef<number>(0);
  const referenceElRef = React.useRef<HTMLElement | null>(null);

  const showTooltip = React.useCallback(
    (data: TooltipData) => {
      if (timeoutRef.current) clearTimeout(timeoutRef.current);
      if (currentTooltip !== null) {
        setInstant(true);
        setCurrentTooltip(data);
        return;
      }
      const now = Date.now();
      const withinSwitchWindow = now - lastCloseTimeRef.current < closeDelay;
      const delay = withinSwitchWindow ? 0 : openDelay;
      timeoutRef.current = window.setTimeout(
        () => {
          setInstant(withinSwitchWindow);
          setCurrentTooltip(data);
        },
        delay,
      );
    },
    [openDelay, closeDelay, currentTooltip],
  );

  const updateTooltip = React.useCallback((id: string, contentProps: HTMLMotionProps<'div'>, contentAsChild: boolean) => {
    setCurrentTooltip((current) => {
      if (current?.id !== id) return current;
      const previous = current.contentProps;
      const keys = new Set([...Object.keys(previous), ...Object.keys(contentProps)]);
      for (const key of keys) {
        if (key !== 'children' && (previous as Record<string, unknown>)[key] !== (contentProps as Record<string, unknown>)[key]) {
          return { ...current, contentProps, contentAsChild };
        }
      }
      return current;
    });
  }, []);

  const hideTooltip = React.useCallback(() => {
    if (timeoutRef.current) clearTimeout(timeoutRef.current);
    timeoutRef.current = window.setTimeout(() => {
      setCurrentTooltip(null);
      lastCloseTimeRef.current = Date.now();
    }, closeDelay);
  }, [closeDelay]);

  const hideImmediate = React.useCallback(() => {
    if (timeoutRef.current) clearTimeout(timeoutRef.current);
    setCurrentTooltip(null);
    lastCloseTimeRef.current = Date.now();
  }, []);

  const setReferenceEl = React.useCallback((el: HTMLElement | null) => {
    referenceElRef.current = el;
  }, []);

  React.useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') hideImmediate();
    };
    const onScroll = (event: Event) => {
      if (event.target instanceof Element && event.target.closest('[data-scrollable-tooltip]')) return;
      hideImmediate();
    };
    window.addEventListener('keydown', onKeyDown, true);
    window.addEventListener('scroll', onScroll, true);
    window.addEventListener('resize', hideImmediate, true);
    return () => {
      window.removeEventListener('keydown', onKeyDown, true);
      window.removeEventListener('scroll', onScroll, true);
      window.removeEventListener('resize', hideImmediate, true);
    };
  }, [hideImmediate]);

  return (
    <GlobalTooltipProvider
      value={{
        showTooltip,
        updateTooltip,
        hideTooltip,
        hideImmediate,
        currentTooltip,
        instant,
        transition,
        globalId: id ?? globalId,
        setReferenceEl,
        referenceElRef,
      }}
    >
      {/* 虚拟行卸载不应触发全站布局测量；提示浮层在子树外独立渲染。 */}
      {children}
      <TooltipOverlay />
    </GlobalTooltipProvider>
  );
}

type RenderedTooltipContextType = {
  side: Side;
  align: Align;
  open: boolean;
};

const [RenderedTooltipProvider, useRenderedTooltip] =
  getStrictContext<RenderedTooltipContextType>('RenderedTooltipContext');

type FloatingContextType = {
  context: UseFloatingReturn['context'];
  arrowRef: React.RefObject<SVGSVGElement | null>;
};

const [FloatingProvider, useFloatingContext] =
  getStrictContext<FloatingContextType>('FloatingContext');

const MotionTooltipArrow = motion.create(FloatingArrow);

type TooltipArrowProps = Omit<
  React.ComponentProps<typeof MotionTooltipArrow>, 'context'
> & {
  withTransition?: boolean;
};

function TooltipArrow({
  ref,
  withTransition = true,
  ...props
}: TooltipArrowProps) {
  const { side, align, open } = useRenderedTooltip();
  const { context, arrowRef } = useFloatingContext();
  const { transition, globalId } = useGlobalTooltip();
  React.useImperativeHandle(ref, () => arrowRef.current as SVGSVGElement);

  const deg = { top: 0, right: 90, bottom: 180, left: -90 }[side];

  return (
    <MotionTooltipArrow
      ref={arrowRef}
      context={context}
      data-state={open ? 'open' : 'closed'}
      data-side={side}
      data-align={align}
      data-slot="tooltip-arrow"
      style={{ rotate: deg }}
      layoutId={withTransition ? `tooltip-arrow-${globalId}` : undefined}
      transition={withTransition ? transition : undefined}
      {...props}
    />
  );
}

type TooltipPortalProps = React.ComponentProps<typeof FloatingPortal>;

function TooltipPortal(props: TooltipPortalProps) {
  return <FloatingPortal {...props} />;
}

type TooltipPositionerProps = {
  data: TooltipData;
  open: boolean;
  instant: boolean;
  transition: Transition;
  referenceElRef: React.RefObject<HTMLElement | null>;
  onExitComplete: () => void;
};

function TooltipPositioner({
  data,
  open,
  instant,
  transition,
  referenceElRef,
  onExitComplete,
}: TooltipPositionerProps) {
  const arrowRef = React.useRef<SVGSVGElement | null>(null);
  const { showTooltip, hideTooltip } = useGlobalTooltip();
  const shouldReduceMotion = useReducedMotion() ?? false;
  const insets = useSafeAreaInsets();
  const scrollable = 'data-scrollable-tooltip' in data.contentProps;

  const { refs, x, y, strategy, context, update, isPositioned } = useFloating({
    placement: data.align === 'center' ? data.side : `${data.side}-${data.align}`,
    open,
    whileElementsMounted: autoUpdate,
    middleware: [
      floatingOffset({
        mainAxis: data.sideOffset,
        crossAxis: data.alignOffset,
      }),
      flip(),
      shift({ padding: safeAreaCollisionPadding(insets, 8) }),
      // `arrowRef` is a ref object; Floating UI accepts refs and reads `.current` internally.
      // The hook lint rule (`react-hooks/refs`) flags passing refs during render, but this is safe here.
      // eslint-disable-next-line react-hooks/refs
      floatingArrow({ element: arrowRef }),
    ],
  });

  React.useLayoutEffect(() => {
    if (referenceElRef.current) {
      refs.setReference(referenceElRef.current);
      update();
    }
  }, [referenceElRef, refs, update, data]);

  const ready = x != null && y != null;
  const Component = data.contentAsChild ? Slot : motion.div;
  const resolvedSide = getResolvedSide(context.placement);
  const zIndex = data.contentProps.style?.zIndex;
  const closedState = shouldReduceMotion || instant
    ? { opacity: 0 }
    : { opacity: 0, scale: 0.96, ...initialFromSide(resolvedSide) };
  const openState = shouldReduceMotion || instant
    ? { opacity: 1 }
    : { opacity: 1, scale: 1, x: 0, y: 0 };

  if (!ready) return null;

  return (
    <TooltipPortal>
      <div
        ref={refs.setFloating}
        data-slot="tooltip-overlay"
        data-side={resolvedSide}
        data-align={data.align}
        data-state={open ? 'open' : 'closed'}
        style={{
          position: strategy,
          top: 0,
          left: 0,
          zIndex: typeof zIndex === 'number' || typeof zIndex === 'string' ? zIndex : 80,
          transform: `translate3d(${x!}px, ${y!}px, 0)`,
          visibility: open && !isPositioned ? 'hidden' : undefined,
        }}
      >
        <FloatingProvider value={{ context, arrowRef }}>
          <RenderedTooltipProvider
            value={{
              side: resolvedSide,
              align: data.align,
              open,
            }}
          >
            <Component
              id={`tooltip-${data.id}`}
              role="tooltip"
              data-slot="tooltip-content"
              data-side={resolvedSide}
              data-align={data.align}
              data-state={open ? 'open' : 'closed'}
              initial={instant ? openState : closedState}
              animate={open ? openState : closedState}
              exit={closedState}
              onAnimationComplete={() => {
                if (!open) onExitComplete();
              }}
              transition={instant ? { duration: 0 } : shouldReduceMotion ? { duration: 0.12 } : transition}
              {...data.contentProps}
              onMouseEnter={(event: React.MouseEvent<HTMLDivElement>) => {
                data.contentProps.onMouseEnter?.(event);
                if (scrollable && open && canHover()) showTooltip(data);
              }}
              onMouseLeave={(event: React.MouseEvent<HTMLDivElement>) => {
                data.contentProps.onMouseLeave?.(event);
                if (scrollable) hideTooltip();
              }}
              style={{
                position: 'relative',
                transformOrigin: transformOriginFromSide(resolvedSide),
                ...(data.contentProps?.style || {}),
              }}
            />
          </RenderedTooltipProvider>
        </FloatingProvider>
      </div>
    </TooltipPortal>
  );
}

function TooltipOverlay() {
  const { currentTooltip, instant, transition, referenceElRef } = useGlobalTooltip();

  const [rendered, setRendered] = React.useState<{
    data: TooltipData | null;
    open: boolean;
  }>({ data: currentTooltip, open: currentTooltip !== null });
  const [previousTooltip, setPreviousTooltip] = React.useState(currentTooltip);

  // 仅在来源变化时调整保留的浮层，关闭时仍保留内容供退场动画使用。
  if (previousTooltip !== currentTooltip) {
    setPreviousTooltip(currentTooltip);
    if (currentTooltip) {
      setRendered({ data: currentTooltip, open: true });
    } else {
      setRendered((p) => (p.data ? { ...p, open: false } : p));
    }
  }

  if (!rendered.data) return null;

  return (
    <TooltipPositioner
      key={rendered.data.id}
      data={rendered.data}
      open={rendered.open}
      instant={instant}
      transition={transition}
      referenceElRef={referenceElRef}
      onExitComplete={() => setRendered({ data: null, open: false })}
    />
  );
}

type TooltipProps = {
  children: React.ReactNode;
  side?: Side;
  sideOffset?: number;
  align?: Align;
  alignOffset?: number;
};

function Tooltip({
  children,
  side = 'top',
  sideOffset = 0,
  align = 'center',
  alignOffset = 0,
}: TooltipProps) {
  const id = React.useId();
  const [props, setProps] = React.useState<HTMLMotionProps<'div'>>({});
  const [asChild, setAsChild] = React.useState(false);

  return (
    <LocalTooltipProvider
      value={{
        props,
        setProps,
        asChild,
        setAsChild,
        side,
        sideOffset,
        align,
        alignOffset,
        id,
      }}
    >
      {children}
    </LocalTooltipProvider>
  );
}

type TooltipContentProps = WithAsChild<HTMLMotionProps<'div'>>;

function shallowEqualWithoutChildren(
  a?: HTMLMotionProps<'div'>,
  b?: HTMLMotionProps<'div'>,
) {
  if (a === b) return true;
  if (!a || !b) return false;
  const keysA = Object.keys(a).filter((k) => k !== 'children');
  const keysB = Object.keys(b).filter((k) => k !== 'children');
  if (keysA.length !== keysB.length) return false;
  for (const k of keysA) {
    // @ts-expect-error index
    if (a[k] !== b[k]) return false;
  }
  return true;
}

function TooltipContent({ asChild = false, ...props }: TooltipContentProps) {
  const { setProps, setAsChild, id } = useTooltip();
  const { updateTooltip } = useGlobalTooltip();
  const lastPropsRef = React.useRef<HTMLMotionProps<'div'> | undefined>(
    undefined,
  );

  React.useEffect(() => {
    if (!shallowEqualWithoutChildren(lastPropsRef.current, props)) {
      lastPropsRef.current = props;
      setProps(props);
    }
    updateTooltip(id, props, asChild);
  }, [asChild, id, props, setProps, updateTooltip]);

  React.useEffect(() => {
    setAsChild(asChild);
  }, [asChild, setAsChild]);

  return null;
}

type TooltipTriggerProps = WithAsChild<HTMLMotionProps<'div'>>;

function TooltipTrigger({
  ref,
  onMouseEnter,
  onMouseLeave,
  onFocus,
  onBlur,
  onPointerDown,
  asChild = false,
  ...props
}: TooltipTriggerProps) {
  const {
    props: contentProps,
    asChild: contentAsChild,
    side,
    sideOffset,
    align,
    alignOffset,
    id,
  } = useTooltip();
  const {
    showTooltip,
    hideTooltip,
    hideImmediate,
    currentTooltip,
    setReferenceEl,
  } = useGlobalTooltip();

  const triggerRef = React.useRef<HTMLDivElement>(null);
  React.useImperativeHandle(ref, () => triggerRef.current as HTMLDivElement);

  const suppressNextFocusRef = React.useRef(false);

  const handleOpen = React.useCallback(() => {
    if (!triggerRef.current) return;
    setReferenceEl(triggerRef.current);
    const rect = triggerRef.current.getBoundingClientRect();
    showTooltip({
      contentProps,
      contentAsChild,
      rect,
      side,
      sideOffset,
      align,
      alignOffset,
      id,
    });
  }, [
    showTooltip,
    setReferenceEl,
    contentProps,
    contentAsChild,
    side,
    sideOffset,
    align,
    alignOffset,
    id,
  ]);

  const handlePointerDown = React.useCallback(
    (e: React.PointerEvent<HTMLDivElement>) => {
      onPointerDown?.(e);
      if (e.pointerType !== 'mouse' || currentTooltip?.id === id) {
        suppressNextFocusRef.current = true;
        hideImmediate();
        Promise.resolve().then(() => {
          suppressNextFocusRef.current = false;
        });
      }
    },
    [onPointerDown, currentTooltip?.id, id, hideImmediate],
  );

  const handleMouseEnter = React.useCallback(
    (e: React.MouseEvent<HTMLDivElement>) => {
      onMouseEnter?.(e);
      if (!canHover()) return;
      handleOpen();
    },
    [handleOpen, onMouseEnter],
  );

  const handleMouseLeave = React.useCallback(
    (e: React.MouseEvent<HTMLDivElement>) => {
      onMouseLeave?.(e);
      hideTooltip();
    },
    [hideTooltip, onMouseLeave],
  );

  const handleFocus = React.useCallback(
    (e: React.FocusEvent<HTMLDivElement>) => {
      onFocus?.(e);
      if (suppressNextFocusRef.current) return;
      if (!e.currentTarget.matches(':focus-visible')) return;
      handleOpen();
    },
    [handleOpen, onFocus],
  );

  const handleBlur = React.useCallback(
    (e: React.FocusEvent<HTMLDivElement>) => {
      onBlur?.(e);
      hideTooltip();
    },
    [hideTooltip, onBlur],
  );

  const isOpen = currentTooltip?.id === id;
  const Component = asChild ? Slot : motion.div;

  return (
    <Component
      ref={triggerRef}
      onPointerDown={handlePointerDown}
      onMouseEnter={handleMouseEnter}
      onMouseLeave={handleMouseLeave}
      onFocus={handleFocus}
      onBlur={handleBlur}
      aria-describedby={isOpen ? `tooltip-${id}` : undefined}
      data-slot="tooltip-trigger"
      data-side={side}
      data-align={align}
      data-state={isOpen ? 'open' : 'closed'}
      {...props}
    />
  );
}

export {
  TooltipProvider,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  TooltipArrow,
  type TooltipProviderProps,
  type TooltipProps,
  type TooltipContentProps,
  type TooltipTriggerProps,
  type TooltipArrowProps,
  type TooltipPosition,
  type GlobalTooltipContextType,
  type TooltipContextType,
};
