import * as React from "react"
import * as SelectPrimitive from "@radix-ui/react-select"
import { CheckIcon, ChevronDownIcon, ChevronUpIcon } from "lucide-react"

import { cn } from "@/lib/utils"
import { safeAreaCollisionPadding, useSafeAreaInsets } from "@/hooks/use-safe-area-insets"
import { useFloatingLayerIndex } from "./floating-layer"

function Select({
  ...props
}: React.ComponentProps<typeof SelectPrimitive.Root>) {
  return <SelectPrimitive.Root data-slot="select" {...props} />
}

function SelectGroup({
  ...props
}: React.ComponentProps<typeof SelectPrimitive.Group>) {
  return <SelectPrimitive.Group data-slot="select-group" {...props} />
}

function SelectValue({
  ...props
}: React.ComponentProps<typeof SelectPrimitive.Value>) {
  return <SelectPrimitive.Value data-slot="select-value" {...props} />
}

export const selectTriggerClassName =
  "select-control border-input enabled:cursor-pointer enabled:hover:*:bg-primary/5 enabled:not-aria-invalid:hover:border-primary/55 data-[placeholder]:text-muted-foreground focus-visible:border-ring focus-visible:*:ring-ring/50 aria-invalid:*:ring-destructive/20 dark:aria-invalid:*:ring-destructive/40 aria-invalid:border-destructive flex w-fit items-center rounded-xl text-sm whitespace-nowrap transition-[color,border-color] duration-150 ease-emphasized motion-reduce:transition-none outline-hidden focus-visible:*:ring-[3px] disabled:cursor-not-allowed disabled:opacity-50 data-[size=default]:h-9 data-[size=sm]:h-8 motion-safe:enabled:pressed:*:scale-[0.98] motion-reduce:enabled:pressed:*:opacity-75"

// 焦点环与边框都画在缩放的内层，Radix 仍用外层的固定尺寸定位弹层。
function SelectTriggerContent({ children }: React.PropsWithChildren) {
  return (
    <span className="flex size-full min-w-0 items-center justify-between gap-2 rounded-[inherit] border border-inherit bg-transparent px-3 py-2 shadow-xs dark:bg-background/50 motion-safe:transition-[scale,background-color,box-shadow] motion-safe:duration-150 ease-emphasized [&_svg:not([class*='text-'])]:text-muted-foreground *:data-[slot=select-value]:line-clamp-1 *:data-[slot=select-value]:flex *:data-[slot=select-value]:items-center *:data-[slot=select-value]:gap-2 [&_svg]:pointer-events-none [&_svg]:shrink-0 [&_svg:not([class*='size-'])]:size-4">
      {children}
      <ChevronDownIcon aria-hidden="true" className="size-4 opacity-50" />
    </span>
  )
}

function SelectTrigger({
  className,
  size = "default",
  children,
  onPointerDown,
  onClick,
  ...props
}: React.ComponentProps<typeof SelectPrimitive.Trigger> & {
  size?: "sm" | "default"
}) {
  return (
    <SelectPrimitive.Trigger
      data-slot="select-trigger"
      data-size={size}
      className={cn(selectTriggerClassName, className)}
      onPointerDown={(event) => {
        onPointerDown?.(event)
        // 跳过 Radix 在鼠标按下时的展开逻辑，和触屏一样由完整的 click 打开。
        if (event.pointerType === "mouse") event.preventDefault()
      }}
      onClick={(event) => {
        onClick?.(event)
        // 保留 Ctrl + 单击呼出系统上下文菜单的行为。
        if (event.ctrlKey) event.preventDefault()
      }}
      {...props}
    >
      <SelectTriggerContent>{children}</SelectTriggerContent>
    </SelectPrimitive.Trigger>
  )
}

function SelectContent({
  className,
  children,
  position = "popper",
  align = "center",
  sideOffset = 0,
  collisionPadding,
  style,
  ...props
}: React.ComponentProps<typeof SelectPrimitive.Content>) {
  const insets = useSafeAreaInsets()
  const zIndex = useFloatingLayerIndex()
  return (
    <SelectPrimitive.Portal>
      <SelectPrimitive.Content
        data-slot="select-content"
        className={cn(
          "scrollbar bg-popover text-popover-foreground data-[state=open]:animate-in data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=open]:fade-in-0 motion-safe:data-[state=closed]:zoom-out-95 motion-safe:data-[state=open]:zoom-in-95 motion-safe:data-[state=open]:blur-in-8 motion-safe:data-[state=closed]:blur-out-8 motion-safe:data-[side=bottom]:slide-in-from-top-2 motion-safe:data-[side=left]:slide-in-from-right-2 motion-safe:data-[side=right]:slide-in-from-left-2 motion-safe:data-[side=top]:slide-in-from-bottom-2 motion-safe:data-[state=closed]:data-[side=bottom]:slide-out-to-top-2 motion-safe:data-[state=closed]:data-[side=left]:slide-out-to-right-2 motion-safe:data-[state=closed]:data-[side=right]:slide-out-to-left-2 motion-safe:data-[state=closed]:data-[side=top]:slide-out-to-bottom-2 relative z-50 max-h-(--radix-select-content-available-height) min-w-[8rem] origin-(--radix-select-content-transform-origin) overflow-x-hidden overflow-y-auto rounded-2xl border shadow-md animation-duration-220 motion-reduce:animation-duration-150 [--tw-ease:cubic-bezier(0.25,0.46,0.45,0.94)]",
          className
        )}
        position={position}
        align={align}
        sideOffset={position === "popper" ? sideOffset + 4 : sideOffset}
        collisionPadding={safeAreaCollisionPadding(insets, collisionPadding)}
        style={{ zIndex, ...style }}
        {...props}
      >
        <SelectScrollUpButton />
        <SelectPrimitive.Viewport
          className={cn(
            "p-1",
            position === "popper" &&
              "h-[var(--radix-select-trigger-height)] w-full min-w-[var(--radix-select-trigger-width)] scroll-my-1"
          )}
        >
          {children}
        </SelectPrimitive.Viewport>
        <SelectScrollDownButton />
      </SelectPrimitive.Content>
    </SelectPrimitive.Portal>
  )
}

function SelectLabel({
  className,
  ...props
}: React.ComponentProps<typeof SelectPrimitive.Label>) {
  return (
    <SelectPrimitive.Label
      data-slot="select-label"
      className={cn("text-muted-foreground px-2 py-1.5 text-xs", className)}
      {...props}
    />
  )
}

function SelectItem({
  className,
  children,
  ...props
}: React.ComponentProps<typeof SelectPrimitive.Item>) {
  return (
    <SelectPrimitive.Item
      data-slot="select-item"
      className={cn(
        "focus:bg-accent focus:text-accent-foreground focus:[&_svg:not([class*='text-'])]:text-accent-foreground [&_svg:not([class*='text-'])]:text-muted-foreground relative flex w-full cursor-pointer active:opacity-80 items-center gap-2 rounded-xl py-1.5 pr-8 pl-2 text-sm outline-hidden select-none data-[disabled]:pointer-events-none data-[disabled]:opacity-50 [&_svg]:pointer-events-none [&_svg]:shrink-0 [&_svg:not([class*='size-'])]:size-4 *:[span]:last:flex *:[span]:last:items-center *:[span]:last:gap-2",
        className
      )}
      {...props}
    >
      <span className="absolute right-2 flex size-3.5 items-center justify-center">
        <SelectPrimitive.ItemIndicator>
          <CheckIcon className="size-4" />
        </SelectPrimitive.ItemIndicator>
      </span>
      <SelectPrimitive.ItemText>{children}</SelectPrimitive.ItemText>
    </SelectPrimitive.Item>
  )
}

function SelectSeparator({
  className,
  ...props
}: React.ComponentProps<typeof SelectPrimitive.Separator>) {
  return (
    <SelectPrimitive.Separator
      data-slot="select-separator"
      className={cn("bg-border pointer-events-none -mx-1 my-1 h-px", className)}
      {...props}
    />
  )
}

function SelectScrollUpButton({
  className,
  ...props
}: React.ComponentProps<typeof SelectPrimitive.ScrollUpButton>) {
  return (
    <SelectPrimitive.ScrollUpButton
      data-slot="select-scroll-up-button"
      className={cn(
        "flex cursor-default items-center justify-center py-1",
        className
      )}
      {...props}
    >
      <ChevronUpIcon className="size-4" />
    </SelectPrimitive.ScrollUpButton>
  )
}

function SelectScrollDownButton({
  className,
  ...props
}: React.ComponentProps<typeof SelectPrimitive.ScrollDownButton>) {
  return (
    <SelectPrimitive.ScrollDownButton
      data-slot="select-scroll-down-button"
      className={cn(
        "flex cursor-default items-center justify-center py-1",
        className
      )}
      {...props}
    >
      <ChevronDownIcon className="size-4" />
    </SelectPrimitive.ScrollDownButton>
  )
}

export {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectLabel,
  SelectScrollDownButton,
  SelectScrollUpButton,
  SelectSeparator,
  SelectTrigger,
  SelectTriggerContent,
  SelectValue,
}
