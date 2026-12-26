
import { lazy, useState, useEffect, useRef, type ComponentType } from 'react';
import { motion, AnimatePresence, useReducedMotion } from "motion/react"
import { useAuth } from '@/api/user';
import { LoginForm } from '@/components/modules/login';
import { APIKeyDashboard } from '@/components/modules/apikey-dashboard';
import { ChannelForm } from '@/components/modules/channel/Form';
import { ContentLoader } from '@/route/content-loader';
import { useNavStore } from '@/components/modules/navbar';
import Logo from '@/components/modules/logo';
import { Toolbar } from '@/components/modules/toolbar';
import { AppShell, BuiltinHeader, BuiltinNavBar, BuiltinToolbar } from '@/components/app-shell';
import { ExtensionBoundary, ExtensionHostProvider, ExtensionSlot, extensionRegistry, type TargetMetadata } from '@/extensions';
import { CONTENT_MAP, ROUTES, useResolvedRoutes } from '@/route/config';
import {
    DURATION,
    EASING,
    REDUCED_MOTION_TRANSITION,
} from '@/lib/animations/fluid-transitions';
import {
    apiKeyDashboardStatsQueryOptions,
    apiKeyListQueryOptions,
    channelListQueryOptions,
    groupListQueryOptions,
    modelChannelListQueryOptions,
    modelListQueryOptions,
    statsAPIKeyQueryOptions,
    statsDailyQueryOptions,
    statsHourlyQueryOptions,
    statsTodayQueryOptions,
    statsTotalQueryOptions,
} from '@/api/queries';
import { useQueryClient } from '@tanstack/react-query';
import { logger } from '@/lib/logger';

function timeout(ms: number) {
    return new Promise<void>((resolve) => setTimeout(resolve, ms));
}

interface ShellBoundaryProps {
    routes: Array<{ id: string; label: string; isExtension?: boolean }>;
    activeId: string;
    navigate: (id: string) => void;
    content: React.ReactNode;
    actions: React.ReactNode;
}

function DefaultWorkbenchShell({ content, actions }: ShellBoundaryProps) {
    return (
        <AppShell actions={actions}>
            {content}
        </AppShell>
    );
}

function registerCoreTarget<P extends object>(
    id: string, type: TargetMetadata['type'], original: ComponentType<P>, description?: string,
) {
    extensionRegistry.registerTarget({ id, type, propsVersion: 1, description }, original);
}

// 在扩展 setup 前提供原实现。直接引用边界内部的组件，避免递归解析同一目标或提前加载页面。
registerCoreTarget('core.layout.shell', 'layout', DefaultWorkbenchShell, 'Authenticated admin layout shell');
registerCoreTarget('core.layout.navbar', 'component', BuiltinNavBar, 'Primary navigation bar');
registerCoreTarget('core.layout.header', 'component', BuiltinHeader, 'Top page header');
registerCoreTarget('core.layout.toolbar', 'component', BuiltinToolbar, 'Page toolbar actions');
for (const route of ROUTES) {
    registerCoreTarget(`core.page.${route.id}`, 'page', route.component);
}
registerCoreTarget('core.home.activity', 'component', lazy(() =>
    import('@/components/modules/home').then(m => ({ default: m.BuiltinHomeActivity }))));
registerCoreTarget('core.home.hourlyChart', 'component', lazy(() =>
    import('@/components/modules/home').then(m => ({ default: m.BuiltinHourlyChart }))));
registerCoreTarget('core.channel.card', 'component', lazy(() =>
    import('@/components/modules/channel/Card').then(m => ({ default: m.DefaultChannelCardBody }))));
registerCoreTarget('core.channel.edit.dialog', 'component', lazy(() =>
    import('@/components/modules/channel/Card').then(m => ({ default: m.DefaultChannelEditDialogBody }))));
registerCoreTarget('core.channel.edit.form', 'component', ChannelForm);
registerCoreTarget('core.log.item', 'component', lazy(() =>
    import('@/components/modules/log/Item').then(m => ({ default: m.BuiltinLogCard }))));
registerCoreTarget('core.log.detail', 'component', lazy(() =>
    import('@/components/modules/log/Item').then(m => ({ default: m.BuiltinLogDetail }))));

export function AppContainer() {
    const { isAuthenticated, isAPIKeyAuth, isLoading: authLoading } = useAuth();
    const { activeItem, setActiveItem } = useNavStore();
    const resolvedRoutes = useResolvedRoutes();
    const queryClient = useQueryClient();
    const shouldReduceMotion = useReducedMotion() ?? false;

    const [bootstrapComplete, setBootstrapComplete] = useState(false);
    const bootstrapStartedRef = useRef(false);

    // 首屏最早的 server-rendered loader：一旦客户端开始渲染，就淡出移除
    useEffect(() => {
        const el = document.getElementById('initial-loader');
        if (!el) return;

        el.classList.add('octo-hide');
        const timer = setTimeout(() => el.remove(), 220);
        return () => clearTimeout(timer);
    }, []);

    useEffect(() => {
        if (authLoading) return;
        if (!isAuthenticated) return;

        if (bootstrapStartedRef.current) return;
        bootstrapStartedRef.current = true;

        let cancelled = false;

        (async () => {
            try {
                const prefetches: Array<Promise<unknown>> = [];

                // API Key 认证模式：预取 dashboard stats
                if (isAPIKeyAuth) {
                    prefetches.push(queryClient.prefetchQuery(apiKeyDashboardStatsQueryOptions));
                } else if (extensionRegistry.getShellContentMode() !== 'custom') {
                    // 普通用户认证模式：预取对应页面数据（整站接管时跳过原页面预取）
                    const component = CONTENT_MAP[activeItem];
                    if (component?.preload) {
                        prefetches.push(component.preload());
                    }

                    switch (activeItem) {
                        case 'home': {
                            prefetches.push(
                                queryClient.prefetchQuery(statsTodayQueryOptions),
                                queryClient.prefetchQuery(statsTotalQueryOptions),
                                queryClient.prefetchQuery(statsDailyQueryOptions),
                                queryClient.prefetchQuery(statsHourlyQueryOptions),
                                queryClient.prefetchQuery(channelListQueryOptions),
                                queryClient.prefetchQuery(apiKeyListQueryOptions),
                                queryClient.prefetchQuery(statsAPIKeyQueryOptions),
                                queryClient.prefetchQuery(modelListQueryOptions),
                            );
                            break;
                        }
                        case 'channel': {
                            prefetches.push(queryClient.prefetchQuery(channelListQueryOptions));
                            break;
                        }
                        case 'group': {
                            prefetches.push(
                                queryClient.prefetchQuery(groupListQueryOptions),
                                queryClient.prefetchQuery(modelChannelListQueryOptions),
                            );
                            break;
                        }
                        case 'model': {
                            prefetches.push(queryClient.prefetchQuery(modelListQueryOptions));
                            break;
                        }
                        case 'setting': {
                            prefetches.push(queryClient.prefetchQuery(apiKeyListQueryOptions));
                            break;
                        }
                        default:
                            break;
                    }
                }

                await Promise.race([
                    Promise.allSettled(prefetches),
                    timeout(5000),
                ]);
            } catch (e) {
                logger.warn('bootstrap prefetch failed:', e);
            } finally {
                if (!cancelled) setBootstrapComplete(true);
            }
        })();

        return () => {
            cancelled = true;
        };
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [authLoading, isAuthenticated]);

    // 加载状态
    const isLoading =
        authLoading ||
        (isAuthenticated && !bootstrapComplete);

    // 加载页面
    if (isLoading) {
        return (
            <div className="min-h-dvh flex items-center justify-center bg-background pt-(--safe-area-top) pr-(--safe-area-right) pb-(--safe-area-bottom) pl-(--safe-area-left)">
                <Logo size={120} animate />
            </div>
        );
    }

    // API Key 认证模式 - 显示 API Key Dashboard（不加载管理端扩展）
    if (isAPIKeyAuth) {
        return <APIKeyDashboard />;
    }

    // 登录页面（不加载管理端扩展）
    if (!isAuthenticated) {
        return <LoginForm />;
    }

    const mainContent = (
        <div className="relative flex w-full min-w-0 flex-1 flex-col">
            <AnimatePresence mode="popLayout" initial={false}>
                <motion.div
                    key={activeItem}
                    initial={false}
                    animate={shouldReduceMotion ? { opacity: 1 } : { opacity: 1, scale: 1, filter: 'none' }}
                    exit={shouldReduceMotion ? { opacity: 0 } : { opacity: 0, scale: 0.98, filter: 'blur(6px)' }}
                    transition={shouldReduceMotion ? REDUCED_MOTION_TRANSITION : { duration: DURATION.page, ease: EASING.easeOutCubic }}
                    className="flex w-full flex-1 flex-col origin-top"
                >
                    <ContentLoader activeRoute={activeItem} />
                </motion.div>
            </AnimatePresence>
        </div>
    );

    const actions = (
        <div className="flex items-center gap-2">
            <ExtensionSlot id="toolbar.actions" />
            <Toolbar />
        </div>
    );
    // 自定义外壳或页头复用 actions 时，也要应用工具栏的扩展贡献。
    const actionsNode = (
        <ExtensionBoundary
            id="core.layout.toolbar"
            defaultComponent={BuiltinToolbar}
            componentProps={{ actions }}
        />
    );

    // 主界面：将 core.layout.shell 边界置于 AppShell 之外，允许私有工作台接管整站外壳。
    return (
        <ExtensionHostProvider enabled={isAuthenticated && !isAPIKeyAuth}>
            <ExtensionBoundary
                id="core.layout.shell"
                defaultComponent={DefaultWorkbenchShell}
                componentProps={{
                    routes: resolvedRoutes.map((r) => ({ id: r.id, label: r.label, isExtension: r.isExtension })),
                    activeId: activeItem,
                    navigate: (id: string) => setActiveItem(id),
                    content: mainContent,
                    actions: actionsNode,
                }}
            />
        </ExtensionHostProvider>
    );
}
