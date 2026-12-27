import type * as React from 'react';
import type * as ReactDOM from 'react-dom';
import type { QueryClient } from '@tanstack/react-query';
import { apiRequest } from '@/api/client';
import type { UIManifestItem } from '@/api/extensions';
import {
    extensionRegistry,
    type ErasedComponent,
    type ExtensionActionDefinition,
    type ExtensionMenuRequest,
    type ExtensionPageDefinition,
} from './registry';
import { sharedExtensionModules } from './shared';
import { openExtensionDialog, type ExtensionDialogOptions } from './dialog-store';

export interface ExtensionSDKContext {
    react: typeof React;
    reactDom: typeof ReactDOM;
    reactDomClient: typeof sharedExtensionModules.reactDomClient;
    jsxRuntime: typeof sharedExtensionModules.jsxRuntime;
    jsxDevRuntime: typeof sharedExtensionModules.jsxDevRuntime;
    theme: typeof sharedExtensionModules.theme;
    icons: typeof sharedExtensionModules.icons;
    components: typeof sharedExtensionModules.components;
    shell: typeof sharedExtensionModules.shell;
    cn: typeof sharedExtensionModules.cn;
    extension: {
        id: string;
        name: string;
        version: string;
        digest: string;
    };
    config: Record<string, unknown>;
    api: {
        request: typeof apiRequest;
        queryClient: QueryClient;
    };
    navigate: (routeId: string) => void;
    t: (key: string, fallback?: string) => string;
    onDispose: (fn: () => void) => void;
    ui: {
        add: (slotId: string, contrib: { id: string; component: ErasedComponent; order?: number; before?: string; after?: string }) => void;
        replace: (targetId: string, component: ErasedComponent, opts?: { contentMode?: 'default' | 'custom'; priority?: number }) => void;
        wrap: (targetId: string, factory: (Next: ErasedComponent) => ErasedComponent, opts?: { priority?: number }) => void;
        modifyProps: (targetId: string, mapper: (props: Record<string, unknown>) => Record<string, unknown>, opts?: { priority?: number }) => void;
        hide: (targetId: string) => void;
        remove: (targetId: string) => void;
        original: (targetId: string) => ErasedComponent | undefined;
        has: (targetId: string) => boolean;
        listTargets: typeof extensionRegistry.listTargets;
        page: (def: Omit<ExtensionPageDefinition, 'extensionId' | 'extensionVersion'>) => void;
        action: (def: Omit<ExtensionActionDefinition, 'extensionId'>) => void;
        openMenu: (req: ExtensionMenuRequest) => void;
        openDialog: (options: ExtensionDialogOptions) => () => void;
        injectCSS: (cssText: string) => () => void;
    };
    dom: {
        on: (
            target: EventTarget,
            event: string,
            handler: EventListenerOrEventListenerObject,
            options?: AddEventListenerOptions | boolean,
        ) => () => void;
        observe: (
            root: Node,
            callback: MutationCallback,
            options?: MutationObserverInit,
        ) => () => void;
    };
    keys: {
        bind: (combo: string, handler: (event: KeyboardEvent) => void) => () => void;
    };
}

function resolveLocaleText(
    locales: UIManifestItem['locales'],
    localeCode: string,
    key: string,
    fallback?: string,
): string {
    if (!locales) return fallback ?? key;
    const normalized = localeCode.toLowerCase().replace('-', '_');
    const candidates = normalized.includes('hant') || normalized.includes('tw') || normalized.includes('hk')
        ? ['zh_hant', 'zh_hans', 'en']
        : normalized.startsWith('zh')
            ? ['zh_hans', 'en']
            : ['en', 'zh_hans'];
    for (const lang of candidates) {
        const dict = locales[lang];
        if (!dict) continue;
        const parts = key.split('.');
        let cur: unknown = dict;
        for (const p of parts) {
            if (cur && typeof cur === 'object' && p in (cur as Record<string, unknown>)) {
                cur = (cur as Record<string, unknown>)[p];
            } else {
                cur = undefined;
                break;
            }
        }
        if (typeof cur === 'string') return cur;
    }
    return fallback ?? key;
}

function matchesKeyCombo(event: KeyboardEvent, combo: string): boolean {
    const parts = combo.toLowerCase().split('+').map((p) => p.trim());
    const key = parts[parts.length - 1];
    const needCtrl = parts.includes('ctrl') || parts.includes('control');
    const needMeta = parts.includes('meta') || parts.includes('cmd');
    const needAlt = parts.includes('alt');
    const needShift = parts.includes('shift');
    return (
        event.ctrlKey === needCtrl &&
        event.metaKey === needMeta &&
        event.altKey === needAlt &&
        event.shiftKey === needShift &&
        event.key.toLowerCase() === key
    );
}

/** 暴露只读宿主共享 React 对象，供外部预编译 ESM 包复用同一份 React 实例。 */
export function ensureGlobalExtensionHost(queryClient: QueryClient) {
    if (typeof window === 'undefined') return;
    const w = window as unknown as Record<string, unknown>;
    if (w.__OCTOPUS_EXTENSION_HOST__) return;
    w.__OCTOPUS_EXTENSION_HOST__ = Object.freeze({
        sdkVersion: 1,
        ...sharedExtensionModules,
        apiRequest,
        queryClient,
    });
    return () => {
        delete w.__OCTOPUS_EXTENSION_HOST__;
    };
}

export function createExtensionSDKContext(
    item: UIManifestItem,
    staging: ReturnType<typeof extensionRegistry.createStaging>,
    deps: {
        queryClient: QueryClient;
        navigate: (routeId: string) => void;
        locale: string;
    },
): ExtensionSDKContext {
    const addDisposer = (fn: () => void) => {
        staging.resources.add(fn);
    };

    const ctx: ExtensionSDKContext = {
        ...sharedExtensionModules,
        extension: {
            id: item.id,
            name: item.name,
            version: item.version,
            digest: item.asset_digest,
        },
        config: item.config ? structuredClone(item.config) : {},
        api: {
            request: apiRequest,
            queryClient: deps.queryClient,
        },
        navigate: (routeId) => {
            if (!staging.resources.disposed) deps.navigate(routeId);
        },
        t: (key, fallback) => resolveLocaleText(item.locales, deps.locale, key, fallback),
        onDispose: addDisposer,
        ui: {
            add: (slotId, contrib) => {
                staging.slots.push({
                    id: contrib.id,
                    extensionId: item.id,
                    extensionVersion: item.version,
                    slotId,
                    priority: item.priority,
                    order: contrib.order,
                    before: contrib.before,
                    after: contrib.after,
                    component: contrib.component,
                });
            },
            replace: (targetId, component, opts) => {
                staging.replacements.push({
                    targetId,
                    entry: {
                        extensionId: item.id,
                        extensionVersion: item.version,
                        priority: opts?.priority ?? item.priority,
                        component,
                        contentMode: opts?.contentMode ?? item.client?.contentMode ?? 'default',
                    },
                });
            },
            wrap: (targetId, factory, opts) => {
                staging.wrappers.push({
                    targetId,
                    entry: {
                        extensionId: item.id,
                        extensionVersion: item.version,
                        priority: opts?.priority ?? item.priority,
                        factory,
                    },
                });
            },
            modifyProps: (targetId, mapper, opts) => {
                staging.propsModifiers.push({
                    targetId,
                    entry: {
                        extensionId: item.id,
                        priority: opts?.priority ?? item.priority,
                        mapper,
                    },
                });
            },
            hide: (targetId) => {
                staging.hides.push({
                    targetId,
                    entry: { extensionId: item.id, mode: 'hide' },
                });
            },
            remove: (targetId) => {
                staging.hides.push({
                    targetId,
                    entry: { extensionId: item.id, mode: 'remove' },
                });
            },
            original: (targetId) => extensionRegistry.original(targetId),
            has: (targetId) => extensionRegistry.hasTarget(targetId),
            listTargets: () => extensionRegistry.listTargets(),
            page: (def) => {
                const namespacedId = def.id.startsWith(`${item.id}.`) ? def.id : `${item.id}.${def.id}`;
                staging.pages.push({
                    ...def,
                    id: namespacedId,
                    extensionId: item.id,
                    extensionVersion: item.version,
                });
            },
            action: (def) => {
                const namespacedId = def.id.startsWith(`${item.id}.`) ? def.id : `${item.id}.${def.id}`;
                staging.actions.push({
                    ...def,
                    id: namespacedId,
                    extensionId: item.id,
                });
            },
            openMenu: (req) => {
                if (!staging.resources.disposed) extensionRegistry.openMenu(req);
            },
            openDialog: (options) => {
                if (staging.resources.disposed) return () => {};
                const close = openExtensionDialog(item.id, options);
                addDisposer(close);
                return close;
            },
            injectCSS: (cssText) => {
                const style = document.createElement('style');
                style.setAttribute('data-octopus-extension-css', item.id);
                style.setAttribute('data-octopus-extension-priority', String(item.priority));
                style.textContent = cssText;
                const following = Array.from(document.head.querySelectorAll<HTMLStyleElement>('style[data-octopus-extension-css]'))
                    .find((other) => Number(other.dataset.octopusExtensionPriority) > item.priority ||
                        (Number(other.dataset.octopusExtensionPriority) === item.priority && (other.dataset.octopusExtensionCss ?? '').localeCompare(item.id) > 0));
                document.head.insertBefore(style, following ?? null);
                const cleanup = () => style.remove();
                addDisposer(cleanup);
                return cleanup;
            },
        },
        dom: {
            on: (target, event, handler, options) => {
                target.addEventListener(event, handler, options);
                const cleanup = () => target.removeEventListener(event, handler, options);
                addDisposer(cleanup);
                return cleanup;
            },
            observe: (root, callback, options) => {
                const observer = new MutationObserver(callback);
                observer.observe(root, options ?? { childList: true, subtree: true });
                const cleanup = () => observer.disconnect();
                addDisposer(cleanup);
                return cleanup;
            },
        },
        keys: {
            bind: (combo, handler) => {
                const listener = (event: KeyboardEvent) => {
                    if (event.isComposing) return;
                    const target = event.target as HTMLElement | null;
                    if (
                        target &&
                        (target.tagName === 'INPUT' ||
                            target.tagName === 'TEXTAREA' ||
                            target.tagName === 'SELECT' ||
                            target.isContentEditable)
                    ) {
                        return;
                    }
                    if (matchesKeyCombo(event, combo)) {
                        handler(event);
                    }
                };
                window.addEventListener('keydown', listener);
                const cleanup = () => window.removeEventListener('keydown', listener);
                addDisposer(cleanup);
                return cleanup;
            },
        },
    };
    return ctx;
}
