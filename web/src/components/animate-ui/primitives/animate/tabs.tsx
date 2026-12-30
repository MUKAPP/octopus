import * as React from 'react';
import { motion, useReducedMotion, type Transition, type HTMLMotionProps } from 'motion/react';

import {
  Highlight,
  HighlightItem,
  type HighlightItemProps,
  type HighlightProps,
} from '@/components/animate-ui/primitives/effects/highlight';
import { getStrictContext } from '@/lib/get-strict-context';
import { useTabAutoScroll } from '@/hooks/use-tab-auto-scroll';
import { Slot, type WithAsChild } from '@/components/animate-ui/primitives/animate/slot';

type TabsContextType = {
  activeValue: string;
  handleValueChange: (value: string) => void;
  focusAndActivate: (currentValue: string, key: string) => void;
  registerTrigger: (value: string, node: HTMLElement | null) => void;
  getTriggerId: (value: string) => string;
  getContentId: (value: string) => string;
};

const [TabsProvider, useTabs] =
  getStrictContext<TabsContextType>('TabsContext');

type BaseTabsProps = React.ComponentProps<'div'> & {
  children: React.ReactNode;
};

type UnControlledTabsProps = BaseTabsProps & {
  defaultValue?: string;
  value?: never;
  onValueChange?: never;
};

type ControlledTabsProps = BaseTabsProps & {
  value: string;
  onValueChange?: (value: string) => void;
  defaultValue?: never;
};

type TabsProps = UnControlledTabsProps | ControlledTabsProps;

function Tabs({
  defaultValue,
  value,
  onValueChange,
  children,
  ...props
}: TabsProps) {
  const [activeValue, setActiveValue] = React.useState<string | undefined>(
    defaultValue,
  );
  const triggersRef = React.useRef(new Map<string, HTMLElement>());
  const activeValueRef = React.useRef(value ?? activeValue);
  const initialSet = React.useRef(defaultValue !== undefined);
  const tabsId = React.useId();
  const isControlled = value !== undefined;

  React.useEffect(() => {
    activeValueRef.current = value ?? activeValue;
  }, [value, activeValue]);

  const registerTrigger = React.useCallback(
    (val: string, node: HTMLElement | null) => {
      if (node) {
        triggersRef.current.set(val, node);
        if (
          !isControlled &&
          activeValueRef.current === undefined &&
          !initialSet.current
        ) {
          setActiveValue(val);
          initialSet.current = true;
        }
      } else {
        triggersRef.current.delete(val);
      }
    },
    [isControlled],
  );

  const handleValueChange = React.useCallback(
    (val: string) => {
      if (!isControlled) setActiveValue(val);
      else onValueChange?.(val);
    },
    [isControlled, onValueChange],
  );

  const getValueId = React.useCallback(
    (val: string) => encodeURIComponent(val),
    [],
  );

  const getTriggerId = React.useCallback(
    (val: string) => `tabs-${tabsId}-trigger-${getValueId(val)}`,
    [getValueId, tabsId],
  );

  const getContentId = React.useCallback(
    (val: string) => `tabs-${tabsId}-content-${getValueId(val)}`,
    [getValueId, tabsId],
  );

  const focusAndActivate = React.useCallback(
    (currentValue: string, key: string) => {
      const triggers = [...triggersRef.current.entries()]
        .filter(([, node]) => {
          const button = node as HTMLButtonElement;
          return !button.disabled && node.getAttribute('aria-disabled') !== 'true';
        })
        .sort(([, first], [, second]) =>
          first.compareDocumentPosition(second) & Node.DOCUMENT_POSITION_FOLLOWING
            ? -1
            : 1,
        );
      const currentIndex = triggers.findIndex(([val]) => val === currentValue);
      if (currentIndex === -1 || triggers.length === 0) return;

      const lastIndex = triggers.length - 1;
      const nextIndex =
        key === 'Home'
          ? 0
          : key === 'End'
            ? lastIndex
            : (currentIndex +
                (key === 'ArrowRight' || key === 'ArrowDown' ? 1 : -1) +
                triggers.length) %
              triggers.length;
      const [nextValue, nextTrigger] = triggers[nextIndex];

      handleValueChange(nextValue);
      nextTrigger.focus();
    },
    [handleValueChange],
  );

  return (
    <TabsProvider
      value={{
        activeValue: (value ?? activeValue) as string,
        handleValueChange,
        focusAndActivate,
        registerTrigger,
        getTriggerId,
        getContentId,
      }}
    >
      <div data-slot="tabs" {...props}>
        {children}
      </div>
    </TabsProvider>
  );
}

type TabsHighlightProps = Omit<HighlightProps, 'controlledItems' | 'value'>;

function TabsHighlight({
  transition = { type: 'spring', stiffness: 200, damping: 25 },
  ...props
}: TabsHighlightProps) {
  const { activeValue } = useTabs();

  return (
    <Highlight
      data-slot="tabs-highlight"
      controlledItems
      value={activeValue}
      transition={transition}
      click={false}
      {...props}
    />
  );
}

type TabsListProps = React.ComponentProps<'div'> & {
  children: React.ReactNode;
};

function TabsList({ ref, ...props }: TabsListProps) {
  const { activeValue } = useTabs();
  const listRef = useTabAutoScroll(activeValue);
  React.useImperativeHandle(ref, () => listRef.current!, [listRef]);

  return <div ref={listRef} role="tablist" data-slot="tabs-list" {...props} />;
}

type TabsHighlightItemProps = HighlightItemProps & {
  value: string;
};

function TabsHighlightItem(props: TabsHighlightItemProps) {
  return <HighlightItem data-slot="tabs-highlight-item" {...props} />;
}

type TabsTriggerProps = WithAsChild<
  {
    value: string;
    children: React.ReactNode;
  } & HTMLMotionProps<'button'>
>;

function TabsTrigger({
  ref,
  value,
  asChild = false,
  onClick,
  onKeyDown,
  disabled,
  ...props
}: TabsTriggerProps) {
  const {
    activeValue,
    handleValueChange,
    focusAndActivate,
    registerTrigger,
    getTriggerId,
    getContentId,
  } = useTabs();

  const localRef = React.useRef<HTMLButtonElement | null>(null);
  React.useImperativeHandle(ref, () => localRef.current as HTMLButtonElement);

  React.useEffect(() => {
    registerTrigger(value, localRef.current);
    return () => registerTrigger(value, null);
  }, [value, registerTrigger]);

  const handleClick = (event: React.MouseEvent<HTMLButtonElement>) => {
    onClick?.(event);
    if (!event.defaultPrevented) handleValueChange(value);
  };

  const handleKeyDown = (event: React.KeyboardEvent<HTMLButtonElement>) => {
    onKeyDown?.(event);
    if (event.defaultPrevented) return;

    if (
      event.key === 'ArrowLeft' ||
      event.key === 'ArrowRight' ||
      event.key === 'ArrowUp' ||
      event.key === 'ArrowDown' ||
      event.key === 'Home' ||
      event.key === 'End'
    ) {
      event.preventDefault();
      focusAndActivate(value, event.key);
    }
  };

  const Component = asChild ? Slot : motion.button;
  const isActive = activeValue === value;

  return (
    <Component
      {...props}
      ref={localRef}
      id={getTriggerId(value)}
      data-slot="tabs-trigger"
      role="tab"
      aria-selected={isActive}
      aria-controls={getContentId(value)}
      aria-disabled={disabled || undefined}
      tabIndex={isActive ? 0 : -1}
      disabled={disabled}
      onClick={handleClick}
      onKeyDown={handleKeyDown}
      data-state={isActive ? 'active' : 'inactive'}
    />
  );
}

type TabsContentsProps = HTMLMotionProps<'div'> & {
  children: React.ReactNode;
  transition?: Transition;
  /** Fill the available height when panels manage their own scrolling. */
  fill?: boolean;
  /** Follow the active panel's own height animation without a second transition. */
  autoHeight?: boolean;
};

function TabsContents({
  children,
  fill = false,
  autoHeight = false,
  transition = {
    type: 'spring',
    stiffness: 300,
    damping: 30,
    bounce: 0,
    restDelta: 0.01,
  },
  ...props
}: TabsContentsProps) {
  const { activeValue } = useTabs();
  const childrenArray = React.Children.toArray(children);
  const activeIndex = childrenArray.findIndex(
    (child): child is React.ReactElement<{ value: string }> =>
      React.isValidElement(child) &&
      typeof child.props === 'object' &&
      child.props !== null && 'value' in child.props &&
      child.props.value === activeValue,
  );

  const containerRef = React.useRef<HTMLDivElement | null>(null);
  const itemRefs = React.useRef<Array<HTMLDivElement | null>>([]);
  const [height, setHeight] = React.useState<number | undefined>(undefined);
  const roRef = React.useRef<ResizeObserver | null>(null);
  const shouldReduceMotion = useReducedMotion() ?? false;
  const animateHeight = !fill && !autoHeight;

  const measure = React.useCallback((index: number, observedBlockSize?: number) => {
    const pane = itemRefs.current[index];
    const container = containerRef.current;
    if (!pane || !container) return 0;

    // 读取不受祖先 transform/scale 影响的布局高度，避免 PageWrapper layout 动画期间测出 0。
    const base = observedBlockSize ?? pane.offsetHeight;
    if (base <= 0) return 0;

    const cs = getComputedStyle(container);
    const isBorderBox = cs.boxSizing === 'border-box';
    const paddingY =
      (parseFloat(cs.paddingTop || '0') || 0) +
      (parseFloat(cs.paddingBottom || '0') || 0);
    const borderY =
      (parseFloat(cs.borderTopWidth || '0') || 0) +
      (parseFloat(cs.borderBottomWidth || '0') || 0);

    let total = base + (isBorderBox ? paddingY + borderY : 0);

    const dpr =
      typeof window !== 'undefined' ? window.devicePixelRatio || 1 : 1;
    total = Math.ceil(total * dpr) / dpr;

    return total;
  }, []);

  React.useEffect(() => {
    if (!animateHeight) return;
    if (roRef.current) {
      roRef.current.disconnect();
      roRef.current = null;
    }

    const pane = itemRefs.current[activeIndex];
    const container = containerRef.current;
    if (!pane || !container) return;

    let rafId = requestAnimationFrame(() => {
      const nextHeight = measure(activeIndex);
      if (nextHeight > 0) {
        setHeight((prev) => (prev === nextHeight ? prev : nextHeight));
      }
    });

    const ro = new ResizeObserver((entries) => {
      const blockSize = entries[0]?.borderBoxSize?.[0]?.blockSize;
      cancelAnimationFrame(rafId);
      rafId = requestAnimationFrame(() => {
        const nextHeight = measure(activeIndex, blockSize);
        if (nextHeight > 0) {
          setHeight((prev) => (prev === nextHeight ? prev : nextHeight));
        }
      });
    });

    ro.observe(pane);

    roRef.current = ro;
    return () => {
      cancelAnimationFrame(rafId);
      ro.disconnect();
      roRef.current = null;
    };
  }, [activeIndex, childrenArray.length, measure, animateHeight]);

  const effectiveTransition = shouldReduceMotion ? { duration: 0.12 } : transition;

  return (
    <motion.div
      ref={containerRef}
      data-slot="tabs-contents"
      style={{ position: 'relative', overflow: 'clip' }}
      animate={animateHeight ? { height: height ?? 'auto' } : undefined}
      transition={effectiveTransition}
      {...props}
    >
      <motion.div
        className={fill ? 'flex h-full -mx-2' : 'flex items-start -mx-2'}
        animate={{ x: activeIndex * -100 + '%' }}
        transition={effectiveTransition}
      >
        {childrenArray.map((child, index) => (
          <div
            key={index}
            ref={(el) => {
              itemRefs.current[index] = el;
            }}
            // 初次测量前也只让当前面板撑高容器，避免首屏按最高面板布局。
            style={!fill && index !== activeIndex ? { height: 0 } : undefined}
            className="w-full shrink-0 px-2"
          >
            {child}
          </div>
        ))}
      </motion.div>
    </motion.div>
  );
}

type TabsContentProps = WithAsChild<
  {
    value: string;
    children: React.ReactNode;
  } & HTMLMotionProps<'div'>
>;

function TabsContent({
  value,
  style,
  asChild = false,
  ...props
}: TabsContentProps) {
  const { activeValue, getTriggerId, getContentId } = useTabs();
  const isActive = activeValue === value;
  const shouldReduceMotion = useReducedMotion() ?? false;

  const Component = asChild ? Slot : motion.div;

  return (
    <Component
      {...props}
      id={getContentId(value)}
      role="tabpanel"
      aria-labelledby={getTriggerId(value)}
      aria-hidden={!isActive}
      data-slot="tabs-content"
      inert={!isActive}
      style={{ overflow: 'clip', ...style }}
      animate={shouldReduceMotion ? { opacity: isActive ? 1 : 0 } : { opacity: isActive ? 1 : 0, filter: isActive ? 'blur(0px)' : 'blur(8px)' }}
      transition={shouldReduceMotion ? { duration: 0.12 } : { duration: 0.36, ease: [0.25, 0.46, 0.45, 0.94] }}
    />
  );
}

export {
  Tabs,
  TabsList,
  TabsHighlight,
  TabsHighlightItem,
  TabsTrigger,
  TabsContents,
  TabsContent,
  type TabsProps,
  type TabsListProps,
  type TabsHighlightProps,
  type TabsHighlightItemProps,
  type TabsTriggerProps,
  type TabsContentsProps,
  type TabsContentProps,
  type TabsContextType,
};
