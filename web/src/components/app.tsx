
import { Component, lazy, useState, useEffect, useCallback, type ComponentType, type ReactNode } from 'react';
import { motion, AnimatePresence, useReducedMotion } from "motion/react"
import { useAuth, useAuthStore } from '@/api/user';
import { LoginForm } from '@/components/modules/login';
import { APIKeyDashboard } from '@/components/modules/apikey-dashboard';
import { ChannelForm, DefaultChannelParamAppend } from '@/components/modules/channel/Form';
import { ContentLoader } from '@/route/content-loader';
import { useNavStore } from '@/components/modules/navbar';
import Logo from '@/components/modules/logo';
import { Toolbar } from '@/components/modules/toolbar';
import { AppShell, BuiltinHeader, BuiltinNavBar, BuiltinToolbar } from '@/components/app-shell';
import { ExtensionBoundary, ExtensionHostProvider, ExtensionSlot, enterSafeUIMode, extensionRegistry, useExtensionRevision, type TargetMetadata } from '@/extensions';
import { CONTENT_MAP, ROUTES, useResolvedRoutes } from '@/route/config';
import {
    DURATION,
    EASING,
    REDUCED_MOTION_TRANSITION,
} from '@/lib/animations/fluid-transitions';
import {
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
import { CORE_SLOTS, CORE_TARGET_PROPS, REGION_PROPS } from '@/extensions/metadata';
import { BuiltinRegion } from '@/extensions/boundary';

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

function DefaultWorkbenchShell({ activeId, content, actions }: ShellBoundaryProps) {
    return (
        <AppShell actions={actions ?? <WorkbenchActions />}>
            {content ?? <BuiltinPageContent activeRoute={activeId} />}
        </AppShell>
    );
}

function registerCoreTarget<P extends object>(
    id: string, type: TargetMetadata['type'], original: ComponentType<P>, description?: string,
) {
    extensionRegistry.registerTarget({ id, type, propsVersion: 1, propsSchema: CORE_TARGET_PROPS[id] ?? {}, description }, original);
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
registerCoreTarget('core.channel.card.header', 'component', lazy(() =>
    import('@/components/modules/channel/Card').then(m => ({ default: m.DefaultChannelCardHeader }))));
registerCoreTarget('core.channel.card.actions', 'component', lazy(() =>
    import('@/components/modules/channel/Card').then(m => ({ default: m.DefaultChannelCardActions }))));
registerCoreTarget('core.channel.edit.dialog', 'component', lazy(() =>
    import('@/components/modules/channel/Card').then(m => ({ default: m.DefaultChannelEditDialogBody }))));
registerCoreTarget('core.channel.edit.form', 'component', ChannelForm);
registerCoreTarget('core.channel.paramAppend', 'component', DefaultChannelParamAppend);
registerCoreTarget('core.log.item', 'component', lazy(() =>
    import('@/components/modules/log/Item').then(m => ({ default: m.BuiltinLogCard }))));
registerCoreTarget('core.log.detail', 'component', lazy(() =>
    import('@/components/modules/log/Item').then(m => ({ default: m.BuiltinLogDetail }))));
registerCoreTarget('core.log.request', 'component', lazy(() =>
    import('@/components/modules/log/Item').then(m => ({ default: m.BuiltinLogBody }))));
registerCoreTarget('core.log.response', 'component', lazy(() =>
    import('@/components/modules/log/Item').then(m => ({ default: m.BuiltinLogBody }))));
for (const [id, props] of Object.entries(REGION_PROPS)) {
    extensionRegistry.registerTarget({
        id, type: 'component', propsVersion: 1, propsSchema: { ...props, children: 'ReactNode' },
        allowedOps: ['wrap', 'decorate', 'replace', 'hide', 'remove', 'disable'],
    }, BuiltinRegion);
}
for (const slot of CORE_SLOTS) extensionRegistry.registerSlot(slot);

interface RootBoundaryState {
    hasError: boolean;
    error: Error | null;
}

function getRootRecoveryCopy() {
    const lang = (typeof document !== 'undefined' ? document.documentElement.lang : '') ||
        (typeof navigator !== 'undefined' ? navigator.language : 'en');
    const normalized = lang.toLowerCase();
    if (normalized.includes('hant') || normalized.includes('tw') || normalized.includes('hk')) {
        return {
            title: '擴充管理容器發生未預期錯誤',
            description: '為避免管理介面無法操作，您可以進入安全介面模式（?safe-ui=1）停用全部動態介面擴充，或重新載入頁面。',
            safeMode: '進入安全介面模式 (?safe-ui=1)',
            reload: '重新載入頁面',
        };
    }
    if (normalized.startsWith('zh')) {
        return {
            title: '扩展管理容器发生未预期错误',
            description: '为避免管理界面无法操作，您可以进入安全界面模式（?safe-ui=1）跳过全部动态界面扩展，或重新加载页面。',
            safeMode: '进入安全界面模式 (?safe-ui=1)',
            reload: '重新加载页面',
        };
    }
    return {
        title: 'Extension host encountered an unexpected error',
        description: 'Enter Safe UI Mode (?safe-ui=1) to bypass all dynamic UI extensions and manage installed packages, or reload the page.',
        safeMode: 'Enter Safe UI Mode (?safe-ui=1)',
        reload: 'Reload page',
    };
}

class RootExtensionErrorBoundary extends Component<{ children: ReactNode }, RootBoundaryState> {
    state: RootBoundaryState = { hasError: false, error: null };

    static getDerivedStateFromError(error: unknown): RootBoundaryState {
        return {
            hasError: true,
            error: error instanceof Error ? error : new Error('Extension host error'),
        };
    }

    componentDidCatch(error: unknown) {
        logger.error('RootExtensionErrorBoundary caught error:', error);
    }

    render() {
        if (!this.state.hasError) {
            return this.props.children;
        }
        const copy = getRootRecoveryCopy();
        return (
            <div role="alert" className="flex min-h-dvh items-center justify-center bg-background p-6 text-foreground">
                <div className="w-full max-w-md space-y-4 rounded-3xl border border-border bg-card p-6 shadow-lg">
                    <h1 className="text-lg font-semibold text-destructive">{copy.title}</h1>
                    <p className="text-sm text-muted-foreground">{copy.description}</p>
                    {this.state.error?.message && (
                        <pre className="scrollbar max-h-32 overflow-auto rounded-xl bg-muted p-3 font-mono text-xs text-destructive">
                            {this.state.error.message}
                        </pre>
                    )}
                    <div className="flex flex-wrap gap-2 pt-2">
                        <button
                            type="button"
                            onClick={enterSafeUIMode}
                            className="pressable inline-flex h-9 items-center justify-center rounded-xl bg-primary px-4 text-xs font-medium text-primary-foreground hover:bg-primary/90"
                        >
                            {copy.safeMode}
                        </button>
                        <button
                            type="button"
                            onClick={() => window.location.reload()}
                            className="pressable inline-flex h-9 items-center justify-center rounded-xl border border-border bg-background px-4 text-xs font-medium hover:bg-accent hover:text-accent-foreground"
                        >
                            {copy.reload}
                        </button>
                    </div>
                </div>
            </div>
        );
    }
}

export function AppContainer() {
    const { isAuthenticated, isAPIKeyAuth, isLoading: authLoading } = useAuth();
    const queryClient = useQueryClient();
    const [pageModuleImported, setPageModuleImported] = useState(false);
    const onPageModuleImported = useCallback(() => setPageModuleImported(true), []);

    // 只延长快点的视觉反馈，不拦截或推迟 click。触屏合成的 :active 不再重复触发按压。
    useEffect(() => {
        let pressed: { control: HTMLElement; pointerId: number; releaseAt?: number; released: boolean } | null = null;
        let frame = 0;
        const clear = () => {
            cancelAnimationFrame(frame);
            pressed?.control.removeAttribute('data-pointer-pressed');
            pressed = null;
        };
        const paint = (now: number) => {
            if (!pressed) return;
            // 从首个渲染帧计时，即使按下和松开发生在同一帧也能看到反馈。
            pressed.releaseAt ??= now + 50;
            if (!pressed.released) return;
            if (now >= pressed.releaseAt) clear();
            else frame = requestAnimationFrame(paint);
        };
        const onPointerDown = (event: PointerEvent) => {
            if (!event.isPrimary || event.button !== 0) return;
            clear();
            if (!(event.target instanceof Element)) return;
            const control = event.target.closest<HTMLElement>('.pressable, .action-row, .select-control, [data-slot="switch"], .press-label');
            if (!control || control.matches(':disabled, [aria-disabled="true"]')) return;
            pressed = { control, pointerId: event.pointerId, released: false };
            control.setAttribute('data-pointer-pressed', '');
            frame = requestAnimationFrame(paint);
        };
        const onPointerEnd = (event: PointerEvent) => {
            if (!pressed || event.pointerId !== pressed.pointerId) return;
            if (event.type === 'pointercancel') return clear();
            pressed.released = true;
            if (pressed.releaseAt !== undefined) paint(performance.now());
        };

        const events = new AbortController();
        const options = { capture: true, passive: true, signal: events.signal };
        document.addEventListener('pointerdown', onPointerDown, options);
        document.addEventListener('pointerup', onPointerEnd, options);
        document.addEventListener('pointercancel', onPointerEnd, options);
        window.addEventListener('blur', clear, { signal: events.signal });
        return () => {
            events.abort();
            clear();
        };
    }, []);

    // 首屏最早的 server-rendered loader：一旦客户端开始渲染，就淡出移除
    useEffect(() => {
        const el = document.getElementById('initial-loader');
        if (!el) return;

        el.classList.add('octo-hide');
        const timer = setTimeout(() => el.remove(), 220);
        return () => clearTimeout(timer);
    }, []);

    // 身份切换不能复用上一身份的查询缓存；管理端扩展仍由加载器负责清理和重载。
    useEffect(() => useAuthStore.subscribe((current, previous) => {
        if (current.isAuthenticated !== previous.isAuthenticated ||
            current.isAPIKeyAuth !== previous.isAPIKeyAuth || current.token !== previous.token) {
            queryClient.clear();
        }
    }), [queryClient]);

    if (authLoading) return <WorkbenchLoader />;
    // 等新文档接管前不展示另一身份的输入或数据；注销失败也不能留在已执行插件的文档。
    if (pageModuleImported && (!isAuthenticated || isAPIKeyAuth)) return <WorkbenchLoader />;
    if (!isAuthenticated) return <LoginForm />;
    if (isAPIKeyAuth) return <APIKeyDashboard />;

    // 先发布本次身份的扩展清单，再挂载管理外壳和任何内置页面的数据消费者。
    return (
        <RootExtensionErrorBoundary>
            <ExtensionHostProvider enabled loading={<WorkbenchLoader />} onPageModuleImported={onPageModuleImported}>
                <AdminWorkbench />
            </ExtensionHostProvider>
        </RootExtensionErrorBoundary>
    );
}

function WorkbenchLoader() {
    return (
        <div className="min-h-dvh flex items-center justify-center bg-background pt-(--safe-area-top) pr-(--safe-area-right) pb-(--safe-area-bottom) pl-(--safe-area-left)">
            <Logo size={120} animate />
        </div>
    );
}

function BuiltinPageContent({ activeRoute }: { activeRoute: string }) {
    const queryClient = useQueryClient();
    const routes = useResolvedRoutes();
    const navigate = useNavStore((s) => s.setActiveItem);
    const shouldReduceMotion = useReducedMotion() ?? false;
    const [bootstrapComplete, setBootstrapComplete] = useState(false);

    useEffect(() => {
        if (bootstrapComplete) return;

        let cancelled = false;

        (async () => {
            try {
                const prefetches: Array<Promise<unknown>> = [];

                {
                    const component = CONTENT_MAP[activeRoute];
                    if (component?.preload) {
                        prefetches.push(component.preload());
                    }

                    switch (activeRoute) {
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
    }, [activeRoute, bootstrapComplete, queryClient]);

    if (!bootstrapComplete) return <WorkbenchLoader />;

    return (
        <div className="relative flex w-full min-w-0 flex-1 flex-col">
            <ExtensionSlot id="app.routes" context={{ routes, activeId: activeRoute, navigate }} />
            <AnimatePresence mode="popLayout" initial={false}>
                <motion.div
                    key={activeRoute}
                    initial={false}
                    animate={shouldReduceMotion ? { opacity: 1 } : { opacity: 1, scale: 1, filter: 'none' }}
                    exit={shouldReduceMotion ? { opacity: 0 } : { opacity: 0, scale: 0.98, filter: 'blur(6px)' }}
                    transition={shouldReduceMotion ? REDUCED_MOTION_TRANSITION : { duration: DURATION.page, ease: EASING.easeOutCubic }}
                    className="flex w-full flex-1 flex-col origin-top"
                >
                    <ContentLoader activeRoute={activeRoute} />
                </motion.div>
            </AnimatePresence>
        </div>
    );
}

function WorkbenchActions() {
    const actions = (
        <div className="flex items-center gap-2">
            <ExtensionSlot id="toolbar.actions" />
            <Toolbar />
        </div>
    );
    // 自定义外壳或页头复用 actions 时，也要应用工具栏的扩展贡献。
    return (
        <ExtensionBoundary
            id="core.layout.toolbar"
            defaultComponent={BuiltinToolbar}
            componentProps={{ actions }}
        />
    );
}

function AdminWorkbench() {
    'use no memo'; // 外壳模式与路由依赖外部注册表修订。
    useExtensionRevision();
    const { activeItem, setActiveItem } = useNavStore();
    const resolvedRoutes = useResolvedRoutes();
    const activeId = resolvedRoutes.some((route) => route.id === activeItem) ? activeItem : 'home';
    const customContent = extensionRegistry.getShellContentMode() === 'custom';
    const activeTitle = resolvedRoutes.find((route) => route.id === activeId)?.label ?? activeId;

    // 位于外壳之外：自定义外壳不渲染 content 时，也能处理卸载及恢复模式的失效页。
    useEffect(() => {
        if (activeId !== activeItem) setActiveItem(activeId);
    }, [activeId, activeItem, setActiveItem]);

    useEffect(() => {
        document.title = `${activeTitle} · Octopus`;
        return () => { document.title = 'Octopus'; };
    }, [activeTitle]);

    return (
        <ExtensionBoundary
            id="core.layout.shell"
            defaultComponent={DefaultWorkbenchShell}
            componentProps={{
                routes: resolvedRoutes.map((r) => ({ id: r.id, label: r.label, isExtension: r.isExtension })),
                activeId,
                navigate: (id: string) => setActiveItem(id),
                content: customContent ? null : <BuiltinPageContent activeRoute={activeId} />,
                actions: customContent ? null : <WorkbenchActions />,
            }}
        />
    );
}
