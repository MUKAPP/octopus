import * as React from "react"
import * as PopoverPrimitive from "@radix-ui/react-popover"

import { cn } from "@/lib/utils"
import { safeAreaCollisionPadding, useSafeAreaInsets } from "@/hooks/use-safe-area-insets"
import { useFloatingLayerIndex } from "./floating-layer"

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
  align = "center",
  sideOffset = 4,
  collisionPadding,
  style,
  ...props
}: React.ComponentProps<typeof PopoverPrimitive.Content>) {
  const insets = useSafeAreaInsets()
  const zIndex = useFloatingLayerIndex()
  return (
    <PopoverPrimitive.Portal>
      <PopoverPrimitive.Content
        data-slot="popover-content"
        align={align}
        sideOffset={sideOffset}
        collisionPadding={safeAreaCollisionPadding(insets, collisionPadding)}
        style={{ zIndex, ...style }}
        className={cn(
          "bg-popover text-popover-foreground data-[state=open]:animate-in data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=open]:fade-in-0 motion-safe:data-[state=closed]:zoom-out-95 motion-safe:data-[state=open]:zoom-in-95 motion-safe:data-[state=open]:blur-in-8 motion-safe:data-[state=closed]:blur-out-8 motion-safe:data-[side=bottom]:slide-in-from-top-2 motion-safe:data-[side=left]:slide-in-from-right-2 motion-safe:data-[side=right]:slide-in-from-left-2 motion-safe:data-[side=top]:slide-in-from-bottom-2 motion-safe:data-[state=closed]:data-[side=bottom]:slide-out-to-top-2 motion-safe:data-[state=closed]:data-[side=left]:slide-out-to-right-2 motion-safe:data-[state=closed]:data-[side=right]:slide-out-to-left-2 motion-safe:data-[state=closed]:data-[side=top]:slide-out-to-bottom-2 z-50 w-72 origin-(--radix-popover-content-transform-origin) rounded-2xl border p-4 shadow-md outline-hidden animation-duration-220 motion-reduce:animation-duration-150 [--tw-ease:cubic-bezier(0.25,0.46,0.45,0.94)]",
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
