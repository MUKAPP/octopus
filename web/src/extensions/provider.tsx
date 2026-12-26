import { useEffect, useState, useSyncExternalStore, type ReactNode } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { useLocale, useTranslations } from 'use-intl';
import { ShieldAlert, RotateCcw } from 'lucide-react';
import { fetchExtensionUIManifest } from '@/api/extensions';
import { useAuthStore } from '@/api/user';
import { resolveAppURL } from '@/lib/base-url';
import { logger } from '@/lib/logger';
import { useNavStore } from '@/components/modules/navbar';
import { Button } from '@/components/ui/button';
import { extensionRegistry } from './registry';
import { createExtensionSDKContext, ensureGlobalExtensionHost } from './sdk';
import { exitSafeUIMode, isSafeUIMode } from './safe-mode';
import { UITargetInspector } from './inspector';
import { IsolatedExtensionFrame } from './isolated-frame';

function ContextMenuPortal() {
    const menu = useSyncExternalStore(extensionRegistry.subscribeUI, extensionRegistry.getMenuRequest);

    useEffect(() => {
        if (!menu) return;
        const close = () => extensionRegistry.closeMenu();
        const onKey = (e: KeyboardEvent) => {
            if (e.key === 'Escape') close();
        };
        window.addEventListener('click', close);
        window.addEventListener('keydown', onKey);
        return () => {
            window.removeEventListener('click', close);
            window.removeEventListener('keydown', onKey);
        };
    }, [menu]);

    if (!menu) return null;
    const rect = menu.anchor.getBoundingClientRect();
    const actions = menu.actions
        .map((id) => extensionRegistry.getAction(id))
        .filter((a): a is NonNullable<typeof a> => Boolean(a));
    if (actions.length === 0) return null;

    return (
        <div
            role="menu"
            className="fixed z-[9995] min-w-44 rounded-xl border border-border bg-popover p-1 text-popover-foreground shadow-lg"
            style={{
                top: Math.min(rect.bottom + 6, window.innerHeight - 160),
                left: Math.min(rect.left, window.innerWidth - 200),
            }}
            onClick={(e) => e.stopPropagation()}
        >
            {actions.map((action) => (
                <button
                    key={action.id}
                    type="button"
                    role="menuitem"
                    className="flex w-full items-center rounded-lg px-2.5 py-1.5 text-left text-xs hover:bg-accent hover:text-accent-foreground"
                    onClick={() => {
                        extensionRegistry.closeMenu();
                        void action.run(menu.context);
                    }}
                >
                    {action.label}
                </button>
            ))}
        </div>
    );
}

/**
 * 仅在已登录的管理端界面挂载扩展加载器；登录页与 API Key 仪表盘绝不执行管理插件代码。
 * 当 ?safe-ui=1 启用时，在任何动态导入前直接跳过全部扩展贡献并提供恢复入口。
 */
export function ExtensionHostProvider({
    enabled,
    children,
    onReady,
}: {
    enabled: boolean;
    children: ReactNode;
    onReady?: () => void;
}) {
    const queryClient = useQueryClient();
    const locale = useLocale();
    const t = useTranslations('extensions');
    const setActiveItem = useNavStore((s) => s.setActiveItem);
    const safeMode = isSafeUIMode();
    const [ready, setReady] = useState(safeMode || !enabled);

    useEffect(() => {
        extensionRegistry.setSafeMode(safeMode);
    }, [safeMode]);

    useEffect(() => {
        if (!enabled || safeMode) {
            onReady?.();
            return;
        }

        let cancelled = false;
        let releaseHost: (() => void) | undefined;
        let pending: ReturnType<typeof extensionRegistry.createStaging> | undefined;

        (async () => {
            try {
                const manifest = await fetchExtensionUIManifest('admin');
                if (cancelled || manifest.disabled) return;

                for (const item of manifest.extensions) {
                    if (cancelled) break;
                    if (item.trust_mode === 'isolated' && item.client_entry_url) {
                        if (item.sdk_major_version !== 1 || (item.client && item.client.apiVersion !== 1)) {
                            extensionRegistry.setPluginInfo({
                                id: item.id,
                                name: item.name,
                                version: item.version,
                                digest: item.asset_digest,
                                trustMode: item.trust_mode,
                                status: 'failed',
                                error: 'Incompatible SDK version',
                            });
                            continue;
                        }
                        const staging = extensionRegistry.createStaging(item.id, item.version);
                        const pageItem = item;
                        const IsolatedPageComponent = function IsolatedPageView() {
                            return <IsolatedExtensionFrame item={pageItem} />;
                        };
                        staging.pages.push({
                            id: item.id,
                            extensionId: item.id,
                            extensionVersion: item.version,
                            label: item.name || item.id,
                            component: IsolatedPageComponent,
                        });
                        extensionRegistry.commitStaging(staging);
                        extensionRegistry.setPluginInfo({
                            id: item.id,
                            name: item.name,
                            version: item.version,
                            digest: item.asset_digest,
                            trustMode: item.trust_mode,
                            status: 'active',
                        });
                        continue;
                    }
                    if (item.trust_mode !== 'trusted-page' || !item.client_entry_url) {
                        extensionRegistry.setPluginInfo({
                            id: item.id,
                            name: item.name,
                            version: item.version,
                            digest: item.asset_digest,
                            trustMode: item.trust_mode,
                            status: 'active',
                        });
                        continue;
                    }
                    if (item.sdk_major_version !== 1 || (item.client && item.client.apiVersion !== 1)) {
                        extensionRegistry.setPluginInfo({
                            id: item.id,
                            name: item.name,
                            version: item.version,
                            digest: item.asset_digest,
                            trustMode: item.trust_mode,
                            status: 'failed',
                            error: `Incompatible SDK version`,
                        });
                        continue;
                    }

                    const staging = extensionRegistry.createStaging(item.id, item.version);
                    pending = staging;
                    try {
                        releaseHost ??= ensureGlobalExtensionHost(queryClient);
                        const mod = (await import(/* @vite-ignore */ resolveAppURL(item.client_entry_url))) as {
                            setup?: (ctx: ReturnType<typeof createExtensionSDKContext>) => void | (() => void) | Promise<void | (() => void)>;
                        };
                        if (cancelled) break;
                        if (typeof mod.setup !== 'function') {
                            throw new Error('UI module must export setup(ctx)');
                        }
                        const sdkCtx = createExtensionSDKContext(item, staging, {
                            queryClient,
                            navigate: (routeId) => setActiveItem(routeId),
                            locale,
                        });
                        const cleanup = await mod.setup(sdkCtx);
                        if (typeof cleanup === 'function') staging.resources.add(cleanup);
                        if (cancelled) break;
                        extensionRegistry.commitStaging(staging, item.client?.requiredTargets);
                        extensionRegistry.setPluginInfo({
                            id: item.id,
                            name: item.name,
                            version: item.version,
                            digest: item.asset_digest,
                            trustMode: item.trust_mode,
                            status: 'active',
                        });
                    } catch (err) {
                        staging.resources.dispose();
                        if (cancelled) break;
                        const message = err instanceof Error ? err.message : String(err);
                        logger.warn(`UI extension ${item.id}@${item.version} failed to load:`, err);
                        extensionRegistry.setPluginInfo({
                            id: item.id,
                            name: item.name,
                            version: item.version,
                            digest: item.asset_digest,
                            trustMode: item.trust_mode,
                            status: 'failed',
                            error: message,
                        });
                    } finally {
                        pending = undefined;
                    }
                }
            } catch (err) {
                logger.warn('failed to fetch extension UI manifest:', err);
            } finally {
                if (!cancelled) {
                    setReady(true);
                    onReady?.();
                }
            }
        })();

        return () => {
            cancelled = true;
            pending?.resources.dispose();
            extensionRegistry.disposeAll();
            if (!releaseHost) return;
            releaseHost();
            // 同页模块不能真正卸载。等退出请求清除认证 Cookie 后再重载，避免中断注销。
            const { isAuthenticated, isAPIKeyAuth, logoutRequest } = useAuthStore.getState();
            if (isAPIKeyAuth) {
                window.location.reload();
            } else if (!isAuthenticated) {
                void logoutRequest?.then((success) => {
                    if (success) window.location.reload();
                });
            }
        };
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [enabled, safeMode]);

    if (!ready && enabled && !safeMode) {
        return null;
    }

    return (
        <>
            {safeMode && (
                <div
                    role="status"
                    className="sticky top-0 z-[9992] flex flex-wrap items-center justify-between gap-2 border-b border-amber-500/40 bg-amber-500/15 px-4 py-2 text-xs text-foreground backdrop-blur"
                >
                    <div className="flex items-center gap-2">
                        <ShieldAlert className="size-4 text-amber-600 dark:text-amber-400" />
                        <span>{t('safeModeBanner')}</span>
                    </div>
                    <div className="flex items-center gap-2">
                        <Button
                            type="button"
                            size="sm"
                            variant="outline"
                            className="h-7 rounded-lg text-xs"
                            onClick={() => setActiveItem('extensions')}
                        >
                            {t('openCenter')}
                        </Button>
                        <Button
                            type="button"
                            size="sm"
                            variant="default"
                            className="h-7 gap-1 rounded-lg text-xs"
                            onClick={exitSafeUIMode}
                        >
                            <RotateCcw className="size-3" />
                            {t('exitSafeMode')}
                        </Button>
                    </div>
                </div>
            )}
            {children}
            <ContextMenuPortal />
            <UITargetInspector />
        </>
    );
}
