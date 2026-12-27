import type { ComponentType } from 'react';
import type { LucideIcon } from 'lucide-react';
import { createElement } from 'react';

export interface TargetMetadata {
    id: string;
    type: 'layout' | 'page' | 'component' | 'action';
    propsVersion: number;
    propsSchema?: Record<string, string>;
    description?: string;
    allowedOps?: Array<'replace' | 'wrap' | 'modifyProps' | 'hide' | 'remove'>;
}

export interface SlotMetadata {
    id: string;
    propsVersion?: number;
    propsSchema: Record<string, string>;
    description?: string;
}

export interface SlotContribution {
    id: string;
    extensionId: string;
    extensionVersion: string;
    slotId: string;
    priority: number;
    order?: number;
    before?: string;
    after?: string;
    component: ComponentType<Record<string, unknown>>;
}

/** 同一插槽内按相对约束做稳定拓扑排序；没有前置依赖的项沿用原有顺序。 */
function sortSlotItems(slotId: string, items: SlotContribution[]): SlotContribution[] {
    items.sort((a, b) =>
        (a.order ?? 100) - (b.order ?? 100) || a.priority - b.priority || a.id.localeCompare(b.id),
    );
    if (!items.some((item) => item.before || item.after)) return items;

    // 只在贡献变更时解析引用。锚点不存在时不加约束，之后加载或卸载锚点会重新排序。
    const pending = items.map((item) => ({
        item,
        predecessors: new Set(items.filter((other) => other.id === item.after || other.before === item.id)),
    }));
    const ordered: SlotContribution[] = [];
    while (pending.length > 0) {
        const index = pending.findIndex(({ predecessors }) => predecessors.size === 0);
        if (index < 0) throw new Error(`Cyclic ordering in slot "${slotId}"`);
        const [{ item }] = pending.splice(index, 1);
        ordered.push(item);
        for (const entry of pending) entry.predecessors.delete(item);
    }
    return ordered;
}

export interface ExtensionPageDefinition {
    id: string;
    extensionId: string;
    extensionVersion: string;
    label: string;
    icon?: LucideIcon;
    order?: number;
    component: ComponentType<Record<string, never>>;
}

export interface ExtensionActionDefinition {
    id: string;
    extensionId: string;
    label: string;
    run: (context?: unknown) => void | Promise<void>;
}

export interface ExtensionMenuRequest {
    anchor: Element;
    actions: string[];
    context?: unknown;
}

export type ErasedComponent = ComponentType<Record<string, unknown>>;

interface ComponentResolution<P extends object> {
    component: ComponentType<P> | null;
    hidden: boolean;
    failed?: boolean;
    ownerId?: string;
    ownerVersion?: string;
}

export interface ReplacementEntry {
    extensionId: string;
    extensionVersion: string;
    priority: number;
    component: ErasedComponent;
    contentMode?: 'default' | 'custom';
}

export interface WrapperEntry {
    extensionId: string;
    extensionVersion: string;
    priority: number;
    factory: (Next: ErasedComponent) => ErasedComponent;
}

export interface PropsModifierEntry {
    extensionId: string;
    priority: number;
    mapper: (props: Record<string, unknown>) => Record<string, unknown>;
}

export interface TargetHideEntry {
    extensionId: string;
    mode: 'hide' | 'remove';
}

export interface TargetRuntimeInfo {
    id: string;
    type: string;
    propsVersion: number;
    propsSchema: Record<string, string>;
    description?: string;
    allowedOps: string[];
    replacedBy?: string;
    wrappedBy: string[];
    hiddenBy?: string;
    defaultProvider: string;
    fallbackProvider: string;
    currentProvider: string;
    modifiedBy: string[];
    contributors: Array<{ id: string; extensionId: string; extensionVersion: string; priority: number; order?: number }>;
}

export interface PluginLoadedInfo {
    id: string;
    name: string;
    version: string;
    digest: string;
    trustMode: string;
    status: 'active' | 'failed' | 'disabled';
    error?: string;
}

// setup 尚未返回时也可能已经安装全局资源。释放后的迟到注册须立即回收。
class ExtensionResources {
    private cleanups: Array<() => void> = [];
    disposed = false;

    add(cleanup: () => void) {
        if (this.disposed) this.run(cleanup);
        else this.cleanups.push(cleanup);
    }

    dispose() {
        this.disposed = true;
        for (const cleanup of this.cleanups.splice(0).reverse()) this.run(cleanup);
    }

    private run(cleanup: () => void) {
        try {
            cleanup();
        } catch {
            // 单个清理函数失败不阻塞其余资源回收。
        }
    }
}

interface StagingRecord {
    extensionId: string;
    extensionVersion: string;
    slots: SlotContribution[];
    hiddenSlots: Array<{ slotId: string; itemId: string }>;
    pages: ExtensionPageDefinition[];
    actions: ExtensionActionDefinition[];
    replacements: Array<{ targetId: string; entry: ReplacementEntry }>;
    wrappers: Array<{ targetId: string; entry: WrapperEntry }>;
    propsModifiers: Array<{ targetId: string; entry: PropsModifierEntry }>;
    hides: Array<{ targetId: string; entry: TargetHideEntry }>;
    resources: ExtensionResources;
}

type Listener = () => void;

class ExtensionRegistry {
    private componentRevision = 0;
    private uiRevision = 0;
    private listeners = new Set<Listener>();
    private uiListeners = new Set<Listener>();
    private targets = new Map<string, TargetMetadata & { original: ErasedComponent }>();
    private slotMetadata = new Map<string, SlotMetadata>();
    private slots = new Map<string, SlotContribution[]>();
    private hiddenSlots = new Map<string, Set<string>>();
    private pages = new Map<string, ExtensionPageDefinition>();
    private actions = new Map<string, ExtensionActionDefinition>();
    private replacements = new Map<string, ReplacementEntry[]>();
    private wrappers = new Map<string, WrapperEntry[]>();
    private propsModifiers = new Map<string, PropsModifierEntry[]>();
    private hides = new Map<string, TargetHideEntry[]>();
    private resources = new Map<string, ExtensionResources>();
    private pluginInfos = new Map<string, PluginLoadedInfo>();
    private resolvedCache = new Map<string, {
        base: ErasedComponent;
        modified: ErasedComponent;
        wrappers: WrapperEntry[];
        result: ComponentResolution<Record<string, unknown>>;
    }>();
    private menuRequest: ExtensionMenuRequest | null = null;
    private inspectorActive = false;
    private safeMode = false;

    subscribe = (listener: Listener) => {
        this.listeners.add(listener);
        return () => {
            this.listeners.delete(listener);
        };
    };

    getRevision = () => this.componentRevision;

    subscribeUI = (listener: Listener) => {
        this.uiListeners.add(listener);
        return () => {
            this.uiListeners.delete(listener);
        };
    };

    getUIRevision = () => this.uiRevision;

    private emit() {
        this.componentRevision += 1;
        for (const listener of this.listeners) {
            listener();
        }
    }

    private emitUI() {
        this.uiRevision += 1;
        for (const listener of this.uiListeners) {
            listener();
        }
    }

    setSafeMode(enabled: boolean) {
        if (this.safeMode === enabled) return;
        this.safeMode = enabled;
        this.emit();
    }

    isSafeMode(): boolean {
        return this.safeMode;
    }

    setInspectorActive(active: boolean) {
        if (this.inspectorActive === active) return;
        this.inspectorActive = active;
        this.emitUI();
    }

    isInspectorActive = () => this.inspectorActive;

    getMenuRequest = () => this.menuRequest;

    openMenu(req: ExtensionMenuRequest) {
        this.menuRequest = req;
        this.emitUI();
    }

    closeMenu() {
        if (!this.menuRequest) return;
        this.menuRequest = null;
        this.emitUI();
    }

    registerTarget<P extends object>(meta: TargetMetadata, defaultComponent: ComponentType<P>) {
        const changed = this.targets.get(meta.id)?.original !== defaultComponent as unknown as ErasedComponent;
        this.targets.set(meta.id, { ...meta, original: defaultComponent as unknown as ErasedComponent });
        if (changed) {
            this.resolvedCache.delete(meta.id);
            this.emit();
        }
    }

    registerSlot(meta: SlotMetadata) {
        this.slotMetadata.set(meta.id, meta);
        this.emit();
    }

    hasTarget(id: string): boolean {
        return this.targets.has(id) || this.slotMetadata.has(id);
    }

    original(id: string): ErasedComponent | undefined {
        return this.targets.get(id)?.original;
    }

    listTargets(): TargetRuntimeInfo[] {
        const out: TargetRuntimeInfo[] = [];
        for (const meta of this.targets.values()) {
            const repls = this.safeMode ? [] : this.replacements.get(meta.id) ?? [];
            const wraps = this.safeMode ? [] : this.wrappers.get(meta.id) ?? [];
            const hidden = this.safeMode ? [] : this.hides.get(meta.id) ?? [];
            out.push({
                id: meta.id,
                type: meta.type,
                propsVersion: meta.propsVersion,
                propsSchema: { ...meta.propsSchema },
                description: meta.description,
                allowedOps: meta.allowedOps ?? ['replace', 'wrap', 'modifyProps', 'hide', 'remove'],
                replacedBy: repls[0]?.extensionId,
                wrappedBy: wraps.map((w) => w.extensionId),
                hiddenBy: hidden[0]?.extensionId,
                defaultProvider: 'core',
                fallbackProvider: 'core',
                currentProvider: repls[0]?.extensionId ?? 'core',
                modifiedBy: this.safeMode ? [] : (this.propsModifiers.get(meta.id) ?? []).map((m) => m.extensionId),
                contributors: [],
            });
        }
        for (const meta of this.slotMetadata.values()) {
            const items = this.getSlotItems(meta.id);
            out.push({
                id: meta.id, type: 'slot', propsVersion: meta.propsVersion ?? 1,
                propsSchema: { ...meta.propsSchema }, description: meta.description,
                allowedOps: ['add'], defaultProvider: 'core', fallbackProvider: 'core',
                currentProvider: items.map((item) => item.extensionId).join(', ') || 'core',
                wrappedBy: [], modifiedBy: [],
                contributors: items.map(({ id, extensionId, extensionVersion, priority, order }) => ({ id, extensionId, extensionVersion, priority, order })),
            });
        }
        return out.sort((a, b) => a.id.localeCompare(b.id));
    }

    setPluginInfo(info: PluginLoadedInfo) {
        this.pluginInfos.set(info.id, info);
        this.emitUI();
    }

    getPluginInfo(extensionId: string) {
        return this.pluginInfos.get(extensionId);
    }

    getPluginInfos(): PluginLoadedInfo[] {
        return Array.from(this.pluginInfos.values()).sort((a, b) => a.id.localeCompare(b.id));
    }

    createStaging(extensionId: string, extensionVersion: string): StagingRecord {
        return {
            extensionId,
            extensionVersion,
            slots: [],
            hiddenSlots: [],
            pages: [],
            actions: [],
            replacements: [],
            wrappers: [],
            propsModifiers: [],
            hides: [],
            resources: new ExtensionResources(),
        };
    }

    /** 原子发布插件暂存贡献；若存在未仲裁的双插件 replace 冲突则直接抛错并回滚暂存。 */
    commitStaging(staging: StagingRecord, requiredTargets?: string[]): void {
        if (requiredTargets) {
            for (const targetId of requiredTargets) {
                if (!this.hasTarget(targetId)) {
                    throw new Error(`Required target "${targetId}" is not registered`);
                }
            }
        }
        const validateUnique = (ids: string[], kind: string) => {
            if (new Set(ids).size !== ids.length) throw new Error(`Duplicate ${kind} in extension "${staging.extensionId}"`);
        };
        validateUnique(staging.replacements.map((item) => item.targetId), 'replacement');
        validateUnique(staging.slots.map((item) => `${item.slotId}:${item.id}`), 'slot contribution');
        validateUnique(staging.pages.map((item) => item.id), 'page');
        validateUnique(staging.actions.map((item) => item.id), 'action');
        for (const page of staging.pages) {
            const existing = this.pages.get(page.id);
            if (existing && existing.extensionId !== staging.extensionId) throw new Error(`Page "${page.id}" is already registered`);
        }
        for (const action of staging.actions) {
            const existing = this.actions.get(action.id);
            if (existing && existing.extensionId !== staging.extensionId) throw new Error(`Action "${action.id}" is already registered`);
        }
        for (const [op, items] of [
            ['replace', staging.replacements], ['wrap', staging.wrappers], ['modifyProps', staging.propsModifiers],
            ...staging.hides.map((item) => [item.entry.mode, [item]] as const),
        ] as const) {
            for (const item of items) {
                const meta = this.targets.get(item.targetId);
                if (this.slotMetadata.has(item.targetId)) throw new Error(`Target "${item.targetId}" is a slot; use add`);
                if (meta?.allowedOps && !meta.allowedOps.includes(op)) throw new Error(`Operation "${op}" is not allowed on "${item.targetId}"`);
            }
        }
        for (const item of staging.replacements) {
            const existing = (this.replacements.get(item.targetId) ?? []).filter(
                (r) => r.extensionId !== staging.extensionId,
            );
            if (existing.length > 0) {
                throw new Error(
                    `Target "${item.targetId}" is already replaced by "${existing[0].extensionId}"`,
                );
            }
        }

        // 先验证整批槽位，避免循环依赖导致旧修订被部分替换。
        const nextSlots = new Map<string, SlotContribution[]>();
        for (const slot of staging.slots) {
            const list = nextSlots.get(slot.slotId) ?? (this.slots.get(slot.slotId) ?? []).filter(
                (item) => item.extensionId !== staging.extensionId,
            );
            list.push(slot);
            nextSlots.set(slot.slotId, list);
        }
        for (const [slotId, list] of nextSlots) nextSlots.set(slotId, sortSlotItems(slotId, list));

        this.removePluginContributions(staging.extensionId);
        for (const [slotId, list] of nextSlots) this.slots.set(slotId, list);
        for (const hs of staging.hiddenSlots) {
            const set = new Set(this.hiddenSlots.get(hs.slotId) ?? []);
            set.add(hs.itemId);
            this.hiddenSlots.set(hs.slotId, set);
        }
        for (const page of staging.pages) {
            this.pages.set(page.id, page);
        }
        for (const act of staging.actions) {
            this.actions.set(act.id, act);
        }
        for (const item of staging.replacements) {
            const list = [...(this.replacements.get(item.targetId) ?? []), item.entry].sort(
                (a, b) => a.priority - b.priority || a.extensionId.localeCompare(b.extensionId),
            );
            this.replacements.set(item.targetId, list);
        }
        for (const item of staging.wrappers) {
            const list = [...(this.wrappers.get(item.targetId) ?? []), item.entry].sort(
                (a, b) => a.priority - b.priority || a.extensionId.localeCompare(b.extensionId),
            );
            this.wrappers.set(item.targetId, list);
        }
        for (const item of staging.propsModifiers) {
            const list = [...(this.propsModifiers.get(item.targetId) ?? []), item.entry].sort(
                (a, b) => a.priority - b.priority || a.extensionId.localeCompare(b.extensionId),
            );
            this.propsModifiers.set(item.targetId, list);
        }
        for (const item of staging.hides) {
            const list = [...(this.hides.get(item.targetId) ?? []), item.entry];
            this.hides.set(item.targetId, list);
        }
        // 挂载后的组件仍能通过 SDK 注册清理函数，即便 setup 没有创建资源。
        this.resources.set(staging.extensionId, staging.resources);
        this.emit();
    }

    private removePluginContributions(extensionId: string) {
        this.resources.get(extensionId)?.dispose();
        this.resources.delete(extensionId);

        for (const [slotId, list] of this.slots.entries()) {
            const next = list.filter((item) => item.extensionId !== extensionId);
            if (next.length === list.length) continue;
            if (next.length > 0) this.slots.set(slotId, sortSlotItems(slotId, next));
            else this.slots.delete(slotId);
        }
        for (const [pageId, page] of this.pages.entries()) {
            if (page.extensionId === extensionId) this.pages.delete(pageId);
        }
        for (const [actId, act] of this.actions.entries()) {
            if (act.extensionId === extensionId) this.actions.delete(actId);
        }
        for (const [targetId, list] of this.replacements.entries()) {
            const next = list.filter((r) => r.extensionId !== extensionId);
            if (next.length > 0) this.replacements.set(targetId, next);
            else this.replacements.delete(targetId);
        }
        for (const [targetId, list] of this.wrappers.entries()) {
            const next = list.filter((w) => w.extensionId !== extensionId);
            if (next.length > 0) this.wrappers.set(targetId, next);
            else this.wrappers.delete(targetId);
        }
        for (const [targetId, list] of this.propsModifiers.entries()) {
            const next = list.filter((m) => m.extensionId !== extensionId);
            if (next.length > 0) this.propsModifiers.set(targetId, next);
            else this.propsModifiers.delete(targetId);
        }
        for (const [targetId, list] of this.hides.entries()) {
            const next = list.filter((h) => h.extensionId !== extensionId);
            if (next.length > 0) this.hides.set(targetId, next);
            else this.hides.delete(targetId);
        }
    }

    disposePlugin(extensionId: string) {
        this.removePluginContributions(extensionId);
        this.pluginInfos.delete(extensionId);
        this.emit();
        this.emitUI();
    }

    disposeAll() {
        for (const id of this.resources.keys()) {
            this.removePluginContributions(id);
        }
        this.pluginInfos.clear();
        this.hiddenSlots.clear();
        this.menuRequest = null;
        this.inspectorActive = false;
        this.emit();
        this.emitUI();
    }

    getShellContentMode(): 'default' | 'custom' {
        if (this.safeMode) return 'default';
        const repls = this.replacements.get('core.layout.shell');
        return repls?.[0]?.contentMode === 'custom' ? 'custom' : 'default';
    }

    getPages(): ExtensionPageDefinition[] {
        if (this.safeMode) return [];
        return Array.from(this.pages.values()).sort(
            (a, b) => (a.order ?? 100) - (b.order ?? 100) || a.id.localeCompare(b.id),
        );
    }

    getAction(actionId: string): ExtensionActionDefinition | undefined {
        return this.actions.get(actionId);
    }

    getSlotItems(slotId: string): SlotContribution[] {
        if (this.safeMode) return [];
        const raw = this.slots.get(slotId) ?? [];
        const hidden = this.hiddenSlots.get(slotId);
        return raw.filter((item) => !hidden?.has(item.id));
    }

    isTargetHidden(targetId: string): boolean {
        if (this.safeMode) return false;
        return (this.hides.get(targetId)?.length ?? 0) > 0;
    }

    /**
     * 解析目标组件：default -> unique replace -> modifyProps -> wrap (优先级小在外层)。
     * 仅包装链变更时重建类型。属性修改使用稳定桥接组件，无关修订不会卸载编辑子树。
     */
    resolveComponent<P extends object>(
        targetId: string,
        defaultComponent: ComponentType<P>,
    ): ComponentResolution<P> {
        if (this.safeMode) {
            return { component: defaultComponent, hidden: false };
        }
        if (this.isTargetHidden(targetId)) {
            return { component: null, hidden: true };
        }
        const repls = this.replacements.get(targetId) ?? [];
        const wraps = this.wrappers.get(targetId) ?? [];
        const mods = this.propsModifiers.get(targetId) ?? [];
        const baseErased = defaultComponent as unknown as ErasedComponent;
        const cached = this.resolvedCache.get(targetId);
        const owner = wraps[0] ?? repls[0];
        const ownership = { ownerId: owner?.extensionId ?? mods[0]?.extensionId, ownerVersion: owner?.extensionVersion };
        if (cached?.base === baseErased && cached.wrappers.length === wraps.length && cached.wrappers.every((entry, i) => entry === wraps[i])) {
            return { ...cached.result, ...ownership } as unknown as ComponentResolution<P>;
        }

        const replacements = this.replacements;
        const propsModifiers = this.propsModifiers;
        const modified = cached?.base === baseErased ? cached.modified : function PropsModifiedBoundary(props: Record<string, unknown>) {
            let nextProps = props;
            for (const mod of propsModifiers.get(targetId) ?? []) nextProps = mod.mapper(nextProps);
            const Inner = replacements.get(targetId)?.[0]?.component ?? baseErased;
            return createElement(Inner, nextProps);
        };
        let Current: ErasedComponent = modified;

        // 工厂在 React 渲染组件前执行；失败时丢弃整条包装链，直到贡献变更再重试。
        let failed = false;
        for (let i = wraps.length - 1; i >= 0; i--) {
            const wrapper = wraps[i];
            try {
                Current = wrapper.factory(Current);
            } catch {
                Current = baseErased;
                failed = true;
                break;
            }
        }

        const result = { component: Current, hidden: false, failed, ...ownership };
        this.resolvedCache.set(targetId, { base: baseErased, modified, wrappers: wraps.slice(), result });
        return result as unknown as ComponentResolution<P>;
    }
}

export const extensionRegistry = new ExtensionRegistry();
