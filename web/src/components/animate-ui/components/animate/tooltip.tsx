import * as React from 'react';

import {
  TooltipProvider as TooltipProviderPrimitive,
  Tooltip as TooltipPrimitive,
  TooltipTrigger as TooltipTriggerPrimitive,
  TooltipContent as TooltipContentPrimitive,
  TooltipArrow as TooltipArrowPrimitive,
  type TooltipProviderProps as TooltipProviderPrimitiveProps,
  type TooltipProps as TooltipPrimitiveProps,
  type TooltipTriggerProps as TooltipTriggerPrimitiveProps,
  type TooltipContentProps as TooltipContentPrimitiveProps,
} from '@/components/animate-ui/primitives/animate/tooltip';
import { cn } from '@/lib/utils';
import { useFloatingLayerIndex } from '@/components/ui/floating-layer';

type TooltipProviderProps = TooltipProviderPrimitiveProps;

function TooltipProvider({ openDelay = 300, ...props }: TooltipProviderProps) {
  return <TooltipProviderPrimitive openDelay={openDelay} {...props} />;
}

type TooltipProps = TooltipPrimitiveProps;

function Tooltip({ sideOffset = 10, ...props }: TooltipProps) {
  return <TooltipPrimitive sideOffset={sideOffset} {...props} />;
}

type TooltipTriggerProps = TooltipTriggerPrimitiveProps;

function TooltipTrigger({ ...props }: TooltipTriggerProps) {
  return <TooltipTriggerPrimitive {...props} />;
}

type TooltipContentProps = Omit<TooltipContentPrimitiveProps, 'asChild'> & {
  children: React.ReactNode;
  innerClassName?: string;
  arrowClassName?: string;
};

function TooltipContent({
  className,
  innerClassName,
  arrowClassName,
  children,
  style,
  ...props
}: TooltipContentProps) {
  const zIndex = useFloatingLayerIndex();
  return (
    <TooltipContentPrimitive
      style={{ zIndex, ...style }}
      className={cn(
        'z-[80] w-fit rounded-xl border border-border bg-popover text-popover-foreground shadow-md',
        className,
      )}
      {...props}
    >
      <div className={cn('text-xs', innerClassName ?? 'overflow-hidden px-3 py-1.5')}>
        <div>{children}</div>
      </div>
      <TooltipArrowPrimitive
        withTransition={false}
        className={cn(
          "fill-popover stroke-border stroke-[1px] size-3 data-[side='bottom']:translate-y-[1px] data-[side='right']:translate-x-[1px] data-[side='left']:translate-x-[-1px] data-[side='top']:translate-y-[-1px]",
          arrowClassName,
        )}
        tipRadius={2}
      />
    </TooltipContentPrimitive>
  );
}

export {
  TooltipProvider,
  Tooltip,
  TooltipTrigger,
  TooltipContent,
  type TooltipProviderProps,
  type TooltipProps,
  type TooltipTriggerProps,
  type TooltipContentProps,
};
