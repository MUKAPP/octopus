import * as React from "react"
import * as PopoverPrimitive from "@radix-ui/react-popover"

import { cn } from "@/lib/utils"
import { safeAreaCollisionPadding, useSafeAreaInsets } from "@/hooks/use-safe-area-insets"
import { useFloatingLayerIndex, useLayerTransition } from "./floating-layer"

function Popover({
  ...props
}: React.ComponentProps<typeof PopoverPrimitive.Root>) {
  return <PopoverPrimitive.Root data-slot="popover" {...props} />
}

function PopoverTrigger({
  ...props
}: React.ComponentProps<typeof PopoverPrimitive.Trigger>) {
  return <PopoverPrimitive.Trigger data-slot="popover-trigger" {...props} />
}

function PopoverContent({
  className,
  ref,
  onInteractOutside,
  align = "center",
  sideOffset = 4,
  collisionPadding,
  style,
  ...props
}: React.ComponentProps<typeof PopoverPrimitive.Content>) {
  const insets = useSafeAreaInsets()
  const zIndex = useFloatingLayerIndex()
  const { contentRef, triggerRef } = useLayerTransition(ref, 'button:enabled:not([tabindex="-1"]), input:enabled:not([type="hidden"]), [tabindex="0"]')
  return (
    <PopoverPrimitive.Portal>
      <PopoverPrimitive.Content
        ref={props.onOpenAutoFocus ? ref : contentRef}
        data-slot="popover-content"
        onInteractOutside={(event) => {
          onInteractOutside?.(event)
          // 触发器自己处理开合。避免重开被记为外部交互，导致下次 Escape 不归还焦点。
          if (event.target instanceof Node && triggerRef.current?.contains(event.target)) event.preventDefault()
        }}
        align={align}
        sideOffset={sideOffset}
        collisionPadding={safeAreaCollisionPadding(insets, collisionPadding)}
        style={{ zIndex, ...style }}
        className={cn(
          "radix-transition motion-popup bg-popover text-popover-foreground z-50 w-72 origin-(--radix-popover-content-transform-origin) rounded-2xl border p-4 shadow-md outline-hidden",
          className
        )}
        {...props}
      />
    </PopoverPrimitive.Portal>
  )
}

function PopoverAnchor({
  ...props
}: React.ComponentProps<typeof PopoverPrimitive.Anchor>) {
  return <PopoverPrimitive.Anchor data-slot="popover-anchor" {...props} />
}

export { Popover, PopoverTrigger, PopoverContent, PopoverAnchor }
