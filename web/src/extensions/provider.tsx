import { useEffect, useRef, useState, useSyncExternalStore, type ReactNode } from 'react';
import { hashKey, useQueryClient } from '@tanstack/react-query';
import { useLocale, useTranslations } from 'use-intl';
import { ShieldAlert, RotateCcw } from 'lucide-react';
import { useAdminUIManifest, type UIManifestItem } from '@/api/extensions';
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
import { registerDeclarativeUI } from './declarative-registration';
import { ExtensionDialogHost } from './dialogs';

function reportPlugin(item: UIManifestItem, error?: string) {
    extensionRegistry.setPluginInfo({
        id: item.id,
        name: item.name,
        version: item.version,
        digest: item.asset_digest,
        trustMode: item.trust_mode,
        status: error === undefined ? 'active' : 'failed',
        error,
    });
}

function supportsSDK(item: UIManifestItem) {
    return item.sdk_major_version === 1 && (!item.client || item.client.apiVersion === 1);
}

function registerHostedUI(item: UIManifestItem) {
    const staging = extensionRegistry.createStaging(item.id, item.version);
    registerDeclarativeUI(staging, item);
    if (item.trust_mode === 'isolated' && item.client_entry_url) {
        if (!supportsSDK(item)) return reportPlugin(item, 'Incompatible SDK version');
        staging.pages.push({
            id: `isolated:${item.id}`,
            extensionId: item.id,
            extensionVersion: item.version,
            label: item.name || item.id,
            component: () => <IsolatedExtensionFrame item={item} />,
        });
    }
    extensionRegistry.commitStaging(staging);
    reportPlugin(item);
}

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
                    className="action-row flex w-full items-center rounded-lg px-2.5 py-1.5 text-left text-xs hover:bg-accent hover:text-accent-foreground"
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
    loading = null,
    onPageModuleImported,
    onReady,
}: {
    enabled: boolean;
    children: ReactNode;
    loading?: ReactNode;
    onPageModuleImported?: () => void;
    onReady?: () => void;
}) {
    const queryClient = useQueryClient();
    const locale = useLocale();
    const t = useTranslations('extensions');
    const setActiveItem = useNavStore((s) => s.setActiveItem);
    const safeMode = isSafeUIMode();
    const [loadComplete, setLoadComplete] = useState(safeMode || !enabled);
    const importedModule = useRef(false);
    const loadedTrustedSignature = useRef<string | null>(null);
    const loadedTrustedIds = useRef<string[]>([]);
    const releaseHostRef = useRef<(() => void) | undefined>(undefined);
    const [pendingReloadRequired, setPendingReloadRequired] = useState(false);
    const ready = loadComplete || pendingReloadRequired;
    const registeredHosted = useRef(new Map<string, UIManifestItem>());
    const { data, error, isFetchedAfterMount } = useAdminUIManifest(enabled && !safeMode);
    // 仅接受本次管理端挂载后成功获取的清单。刷新失败保留现状，成功的空清单仍撤销贡献。
    const [current, setCurrent] = useState<typeof data>();
    if (isFetchedAfterMount && !error && data !== current) setCurrent(data);
    const hosted = current?.hosted;
    const trusted = current?.trusted;
    const unavailable = current?.unavailable;
    const trustedSignature = hashKey((trusted ?? []).map((item) => [
        item.id, item.version, item.asset_digest, item.priority, item.sdk_major_version,
        item.client_entry_url, item.config ?? {},
        [...(item.capabilities ?? item.client?.capabilities ?? [])].sort(),
    ]));

    useEffect(() => {
        extensionRegistry.setSafeMode(safeMode);
        const registered = registeredHosted.current;
        return () => {
            extensionRegistry.disposeAll();
            registered.clear();
        };
    }, [enabled, safeMode]);

    useEffect(() => {
        if (error) logger.warn('failed to fetch extension UI manifest:', error);
    }, [error]);

    // 隔离页和声明式贡献不需要导入同页模块，可以单独热更新。
    useEffect(() => {
        if (!enabled || safeMode) return;
        const registered = registeredHosted.current;
        const next = new Map((hosted ?? []).map((item) => [item.id, item]));
        for (const [id, item] of registered) {
            if (next.get(id) === item) continue;
            extensionRegistry.disposePlugin(id);
            registered.delete(id);
        }
        for (const item of hosted ?? []) {
            if (registered.get(item.id) === item) continue;
            registerHostedUI(item);
            registered.set(item.id, item);
        }
    }, [enabled, safeMode, hosted]);

    useEffect(() => {
        return () => {
            for (const id of loadedTrustedIds.current) {
                extensionRegistry.disposePlugin(id);
            }
            loadedTrustedIds.current = [];
            loadedTrustedSignature.current = null;
            if (!releaseHostRef.current) return;
            releaseHostRef.current();
            releaseHostRef.current = undefined;
            // 同页模块不能真正卸载。等注销请求结束再重载；失败时也通过新文档重新认证。
            const { isAuthenticated, isAPIKeyAuth, logoutRequest } = useAuthStore.getState();
            if (isAPIKeyAuth) {
                window.location.reload();
            } else if (!isAuthenticated) {
                if (logoutRequest) void logoutRequest.then(() => window.location.reload());
                else window.location.reload();
            }
        };
    }, [enabled, safeMode]);

    useEffect(() => {
        if (!enabled || safeMode) {
            onReady?.();
            return;
        }
        if (!isFetchedAfterMount) return;
        // import 一旦开始，模块顶层副作用就无法靠 SDK 清理。保持当前已挂载界面可读，
        // 仅在同页模块发生变更或撤销时显示显式重载提示，由管理员确认后再刷新文档。
        if (importedModule.current) {
            // 上一轮在 import/setup 期间被清理时无法再安全执行一遍，先开放工作台供管理员重载。
            if (trustedSignature !== loadedTrustedSignature.current) {
                setPendingReloadRequired(true);
                if (!ready) onReady?.();
            }
            return;
        }

        let cancelled = false;
        let pending: ReturnType<typeof extensionRegistry.createStaging> | undefined;

        (async () => {
            try {
                for (const item of trusted ?? []) {
                    if (cancelled) break;
                    if (!item.client_entry_url || !supportsSDK(item)) {
                        reportPlugin(item, !item.client_entry_url ? t('installed.missingEntry') : t('installed.incompatibleSdk'));
                        continue;
                    }

                    const staging = extensionRegistry.createStaging(item.id, item.version);
                    registerDeclarativeUI(staging, item);
                    pending = staging;
                    try {
                        for (const targetId of item.client?.requiredTargets ?? []) {
                            const resolvedTarget = extensionRegistry.resolveTargetId(targetId, item.id);
                            if (!extensionRegistry.hasTarget(resolvedTarget)) {
                                throw new Error(`Required target "${targetId}" is not registered`);
                            }
                        }
                        releaseHostRef.current ??= ensureGlobalExtensionHost(queryClient);
                        importedModule.current = true;
                        loadedTrustedSignature.current = null;
                        onPageModuleImported?.();
                        const mod = (await import(/* @vite-ignore */ resolveAppURL(item.client_entry_url))) as {
                            setup?: (ctx: ReturnType<typeof createExtensionSDKContext>) => void | (() => void) | Promise<void | (() => void)>;
                        };
                        if (cancelled) break;
                        if (typeof mod.setup !== 'function') {
                            throw new Error(t('installed.invalidEntryExport'));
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
                        loadedTrustedIds.current.push(item.id);
                        reportPlugin(item);
                    } catch (err) {
                        staging.resources.dispose();
                        if (cancelled) break;
                        const message = err instanceof Error ? err.message : String(err);
                        logger.warn(`UI extension ${item.id}@${item.version} failed to load:`, err);
                        reportPlugin(item, message);
                    } finally {
                        pending = undefined;
                    }
                }
            } finally {
                if (!cancelled) {
                    loadedTrustedSignature.current = trustedSignature;
                    setLoadComplete(true);
                    onReady?.();
                }
            }
        })();

        return () => {
            cancelled = true;
            pending?.resources.dispose();
        };
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [enabled, safeMode, trustedSignature, isFetchedAfterMount, onPageModuleImported]);

    if (!ready && enabled && !safeMode) {
        return loading;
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
            {pendingReloadRequired && !safeMode && (
                <div
                    role="alert"
                    className="sticky top-0 z-[9993] flex flex-wrap items-center justify-between gap-2 border-b border-amber-500/40 bg-amber-500/15 px-4 py-2 text-xs text-foreground backdrop-blur"
                >
                    <div className="flex items-center gap-2">
                        <ShieldAlert className="size-4 text-amber-600 dark:text-amber-400" />
                        <span>{t('reloadRequiredBanner')}</span>
                    </div>
                    <Button
                        type="button"
                        size="sm"
                        variant="default"
                        className="h-7 gap-1 rounded-lg text-xs"
                        onClick={() => window.location.reload()}
                    >
                        <RotateCcw className="size-3" />
                        {t('reloadNow')}
                    </Button>
                </div>
            )}
            {Boolean(unavailable?.length) && !safeMode && (
                <div
                    role="status"
                    className="border-b border-destructive/30 bg-destructive/10 px-4 py-2 text-xs text-destructive"
                >
                    <div className="font-semibold">{t('unavailableUiBanner')}</div>
                    <ul className="mt-1 space-y-0.5 font-mono text-[11px]">
                        {unavailable?.map((u) => (
                            <li key={`${u.id}-${u.version}`}>
                                {u.id}@{u.version}: {u.reason}
                            </li>
                        ))}
                    </ul>
                </div>
            )}
            {children}
            <ExtensionDialogHost />
            <ContextMenuPortal />
            <UITargetInspector />
        </>
    );
}
