import type { ReactNode } from 'react';
import { AnimatePresence, motion, useReducedMotion } from 'motion/react';
import { useTranslations } from 'use-intl';
import Logo from '@/components/modules/logo';
import { NavBar, useNavStore } from '@/components/modules/navbar';
import { useSearchStore } from '@/components/modules/toolbar';
import { useResolvedRoutes } from '@/route/config';
import { ExtensionBoundary } from '@/extensions';
import { cn } from '@/lib/utils';
import {
    DURATION,
    EASING,
    REDUCED_MOTION_ROUTE_TITLE_VARIANTS,
    REDUCED_MOTION_TRANSITION,
    ROUTE_TITLE_VARIANTS,
} from '@/lib/animations/fluid-transitions';

function BuiltinNavBar() {
    return <NavBar />;
}

function BuiltinHeader({ actions }: { actions?: ReactNode }) {
    const { activeItem, direction } = useNavStore();
    const resolvedRoutes = useResolvedRoutes();
    const expandedPage = useSearchStore((s) => s.expandedPage);
    const isMobileSearchExpanded = expandedPage === activeItem;
    const t = useTranslations('navbar');
    const shouldReduceMotion = useReducedMotion() ?? false;
    const routeTitleVariants = shouldReduceMotion
        ? REDUCED_MOTION_ROUTE_TITLE_VARIANTS
        : ROUTE_TITLE_VARIANTS;
    const activeRouteMeta = resolvedRoutes.find((r) => r.id === activeItem);
    const activeTitle = activeRouteMeta?.isExtension
        ? activeRouteMeta.label
        : (t.has(activeItem) ? t(activeItem) : (activeRouteMeta?.label ?? activeItem));

    return (
        <header
            data-octopus-id="core.layout.header"
            className={cn(
                'sticky top-0 z-30 -ml-[calc(0.75rem+var(--safe-area-left))] -mr-[calc(0.75rem+var(--safe-area-right))] flex flex-none items-center pl-[calc(1.25rem+var(--safe-area-left))] pr-[calc(1.25rem+var(--safe-area-right))] pt-[calc(0.75rem+var(--safe-area-top))] pb-4 md:-mx-3 md:px-5 md:pt-[calc(1.5rem+var(--safe-area-top))] md:pb-6',
                isMobileSearchExpanded ? 'gap-x-0 sm:gap-x-2' : 'gap-x-2'
            )}
        >
            <div aria-hidden="true" className="progressive-blur-top">
                <span />
                <span />
                <span />
                <span />
            </div>
            <div className={cn(
                'flex min-w-0 items-center gap-x-2 transition-opacity duration-200 motion-reduce:transition-none',
                isMobileSearchExpanded
                    ? 'pointer-events-none w-0 overflow-hidden opacity-0 sm:pointer-events-auto sm:w-auto sm:flex-1 sm:overflow-visible sm:opacity-100'
                    : 'flex-1 opacity-100'
            )}>
                <Logo size={48} />
                <div className="relative min-w-0 flex-1">
                    <AnimatePresence mode="popLayout" custom={direction} initial={false}>
                        <motion.div
                            key={activeItem}
                            custom={direction}
                            variants={routeTitleVariants}
                            initial="initial"
                            animate="animate"
                            exit="exit"
                            transition={shouldReduceMotion ? REDUCED_MOTION_TRANSITION : { duration: DURATION.page, ease: EASING.easeOutCubic }}
                            className="flex min-w-0 max-w-full items-center"
                        >
                            <h1 className="mt-1 truncate text-3xl font-bold">{activeTitle}</h1>
                        </motion.div>
                    </AnimatePresence>
                </div>
            </div>
            <ExtensionBoundary
                id="core.layout.toolbar"
                defaultComponent={BuiltinToolbar}
                componentProps={{ actions }}
            />
        </header>
    );
}

function BuiltinToolbar({ actions }: { actions?: ReactNode }) {
    const { activeItem } = useNavStore();
    const expandedPage = useSearchStore((s) => s.expandedPage);
    const isMobileSearchExpanded = expandedPage === activeItem;
    if (!actions) return null;
    return (
        <div
            data-octopus-id="core.layout.toolbar"
            className={cn('ml-auto min-w-0', isMobileSearchExpanded ? 'w-full shrink-0 sm:w-auto' : 'shrink-0')}
        >
            {actions}
        </div>
    );
}

// AppShell 保持普通用户界面的稳定布局，统一渲染导航、顶栏和页面内容。
export function AppShell({ children, actions }: { children: ReactNode; actions?: ReactNode }) {
    const shouldReduceMotion = useReducedMotion() ?? false;

    return (
        <motion.div
            key="main-app"
            data-octopus-id="core.layout.shell"
            initial={shouldReduceMotion ? { opacity: 1 } : { opacity: 0 }}
            animate={{ opacity: 1 }}
            transition={shouldReduceMotion ? REDUCED_MOTION_TRANSITION : { duration: DURATION.page }}
            // popLayout 退场页不参与布局，也不应在短页下方留下可滚动区域。clip 不会接管 sticky 的滚动容器。
            className="mx-auto flex min-h-dvh max-w-6xl flex-col pl-[calc(0.75rem+var(--safe-area-left))] pr-[calc(0.75rem+var(--safe-area-right))] md:grid md:overflow-y-clip md:grid-cols-[auto_1fr] md:gap-6 md:pl-[calc(1.5rem+var(--safe-area-left))] md:pr-[calc(1.5rem+var(--safe-area-right))]"
        >
            <ExtensionBoundary
                id="core.layout.navbar"
                defaultComponent={BuiltinNavBar}
                componentProps={{}}
            />
            <main className="flex min-h-dvh w-full min-w-0 flex-1 flex-col">
                <ExtensionBoundary
                    id="core.layout.header"
                    defaultComponent={BuiltinHeader}
                    componentProps={{ actions }}
                />
                {children}
            </main>
            <div aria-hidden="true" className="mobile-bottom-fade md:hidden" />
        </motion.div>
    );
}
