import { lazyWithPreload } from './lazy-with-preload';
import type { ComponentType, LazyExoticComponent } from 'react';
import type { LucideIcon } from 'lucide-react';
import { Home, Radio, Sparkles, FolderTree, Settings, Logs, ChartColumnBig, Puzzle } from 'lucide-react';
import { useMemo } from 'react';
import { useTranslations } from 'use-intl';
import { extensionRegistry } from '@/extensions/registry';
import { useExtensionRevision } from '@/extensions/use-revision';

export type LazyComponent = LazyExoticComponent<ComponentType<Record<string, never>>> & {
    preload: () => Promise<{ default: ComponentType<Record<string, never>> }>;
    retry: () => LazyExoticComponent<ComponentType<Record<string, never>>>;
};

export interface RouteConfig {
    id: string;
    label: string;
    icon: LucideIcon;
    component: LazyComponent;
}

const Home_Module = lazyWithPreload(() => import('@/components/modules/home').then(m => ({ default: m.Home })));
const Analytics_Module = lazyWithPreload(() => import('@/components/modules/analytics').then(m => ({ default: m.Analytics })));
const Channel_Module = lazyWithPreload(() => import('@/components/modules/channel').then(m => ({ default: m.Channel })));
const Model_Module = lazyWithPreload(() => import('@/components/modules/model').then(m => ({ default: m.Model })));
const Group_Module = lazyWithPreload(() => import('@/components/modules/group').then(m => ({ default: m.Group })));
const Log_Module = lazyWithPreload(() => import('@/components/modules/log').then(m => ({ default: m.Log })));
const Extensions_Module = lazyWithPreload(() => import('@/components/modules/extensions').then(m => ({ default: m.Extensions })));
const Setting_Module = lazyWithPreload(() => import('@/components/modules/setting').then(m => ({ default: m.Setting })));

export const ROUTES: RouteConfig[] = [
    { id: 'home', label: 'Home', icon: Home, component: Home_Module },
    { id: 'analytics', label: 'Analytics', icon: ChartColumnBig, component: Analytics_Module },
    { id: 'channel', label: 'Channel', icon: Radio, component: Channel_Module },
    { id: 'group', label: 'Group', icon: FolderTree, component: Group_Module },
    { id: 'model', label: 'Model', icon: Sparkles, component: Model_Module },
    { id: 'log', label: 'Log', icon: Logs, component: Log_Module },
    { id: 'extensions', label: 'Extensions', icon: Puzzle, component: Extensions_Module },
    { id: 'setting', label: 'Setting', icon: Settings, component: Setting_Module },
];

export const CONTENT_MAP = ROUTES.reduce((acc, route) => {
    acc[route.id] = route.component;
    return acc;
}, {} as Record<string, LazyComponent>);

export interface ResolvedRoute {
    id: string;
    label: string;
    icon: LucideIcon;
    order: number;
    isExtension?: boolean;
    extensionComponent?: ComponentType<Record<string, never>>;
}

export function getResolvedRoutes(): ResolvedRoute[] {
    const base: ResolvedRoute[] = ROUTES.map((r, order) => ({
        id: r.id, label: r.label, icon: r.icon, order,
    }));
    const extPages: ResolvedRoute[] = extensionRegistry.getPages().map((p) => ({
        id: p.id, label: p.label, icon: p.icon ?? Puzzle, order: p.order ?? 100,
        isExtension: true, extensionComponent: p.component,
    }));
    return [...base, ...extPages].sort((a, b) => a.order - b.order || a.id.localeCompare(b.id));
}

export function useResolvedRoutes(): ResolvedRoute[] {
    'use no memo'; // 注册表是外部可变状态，保留以修订号为依赖的手动缓存。
    const rev = useExtensionRevision();
    const t = useTranslations('navbar');
    return useMemo(() => {
        void rev;
        return getResolvedRoutes().map((route) => ({
            ...route,
            label: !route.isExtension && t.has(route.id) ? t(route.id) : route.label,
        }));
    }, [rev, t]);
}
