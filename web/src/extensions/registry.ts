import type { ComponentType } from 'react';
import type { LucideIcon } from 'lucide-react';
import { createElement } from 'react';

export interface TargetMetadata {
    id: string;
    type: 'layout' | 'page' | 'component' | 'action';
    propsVersion: number;
    description?: string;
    allowedOps?: Array<'replace' | 'wrap' | 'modifyProps' | 'hide' | 'remove'>;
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
    description?: string;
    allowedOps: string[];
    replacedBy?: string;
    wrappedBy: string[];
    hiddenBy?: string;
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
    disposers: Array<() => void>;
}

type Listener = () => void;

class ExtensionRegistry {
    private componentRevision = 0;
    private uiRevision = 0;
    private listeners = new Set<Listener>();
    private targets = new Map<string, TargetMetadata>();
    private originals = new Map<string, ErasedComponent>();
    private slots = new Map<string, SlotContribution[]>();
    private hiddenSlots = new Map<string, Set<string>>();
    private pages = new Map<string, ExtensionPageDefinition>();
    private actions = new Map<string, ExtensionActionDefinition>();
    private replacements = new Map<string, ReplacementEntry[]>();
    private wrappers = new Map<string, WrapperEntry[]>();
    private propsModifiers = new Map<string, PropsModifierEntry[]>();
    private hides = new Map<string, TargetHideEntry[]>();
    private disposers = new Map<string, Array<() => void>>();
    private pluginInfos = new Map<string, PluginLoadedInfo>();
    private resolvedCache = new Map<string, { rev: number; base: ErasedComponent; component: ErasedComponent; ownerId?: string; ownerVersion?: string }>();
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
        this.listeners.add(listener);
        return () => {
            this.listeners.delete(listener);
        };
    };

    getUIRevision = () => this.uiRevision;

    private emit() {
        this.componentRevision += 1;
        this.resolvedCache.clear();
        for (const listener of this.listeners) {
            listener();
        }
    }

    private emitUI() {
        this.uiRevision += 1;
        for (const listener of this.listeners) {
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

    isInspectorActive(): boolean {
        return this.inspectorActive;
    }

    getMenuRequest(): ExtensionMenuRequest | null {
        return this.menuRequest;
    }

    openMenu(req: ExtensionMenuRequest) {
        this.menuRequest = req;
        this.emitUI();
    }

    closeMenu() {
        if (!this.menuRequest) return;
        this.menuRequest = null;
        this.emitUI();
    }

    registerTarget<P extends object>(meta: TargetMetadata, defaultComponent?: ComponentType<P>) {
        const changed = !this.targets.has(meta.id);
        this.targets.set(meta.id, meta);
        if (defaultComponent && !this.originals.has(meta.id)) {
            this.originals.set(meta.id, defaultComponent as unknown as ErasedComponent);
        }
        if (changed) {
            this.emit();
        }
    }

    hasTarget(id: string): boolean {
        return this.targets.has(id);
    }

    original(id: string): ErasedComponent | undefined {
        return this.originals.get(id);
    }

    listTargets(): TargetRuntimeInfo[] {
        const out: TargetRuntimeInfo[] = [];
        for (const meta of this.targets.values()) {
            const repls = this.replacements.get(meta.id) ?? [];
            const wraps = this.wrappers.get(meta.id) ?? [];
            const hidden = this.hides.get(meta.id) ?? [];
            out.push({
                id: meta.id,
                type: meta.type,
                propsVersion: meta.propsVersion,
                description: meta.description,
                allowedOps: meta.allowedOps ?? ['replace', 'wrap', 'modifyProps', 'hide', 'remove'],
                replacedBy: repls[0]?.extensionId,
                wrappedBy: wraps.map((w) => w.extensionId),
                hiddenBy: hidden[0]?.extensionId,
            });
        }
        return out.sort((a, b) => a.id.localeCompare(b.id));
    }

    setPluginInfo(info: PluginLoadedInfo) {
        this.pluginInfos.set(info.id, info);
        this.emitUI();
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
            disposers: [],
        };
    }

    /** 原子发布插件暂存贡献；若存在未仲裁的双插件 replace 冲突则直接抛错并回滚暂存。 */
    commitStaging(staging: StagingRecord, requiredTargets?: string[]): void {
        if (requiredTargets) {
            for (const targetId of requiredTargets) {
                if (!this.targets.has(targetId)) {
                    throw new Error(`Required target "${targetId}" is not registered`);
                }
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

        // 先移除旧修订贡献，再一次性写入新贡献。
        this.removePluginContributions(staging.extensionId);

        for (const slot of staging.slots) {
            const list = [...(this.slots.get(slot.slotId) ?? []), slot];
            this.slots.set(slot.slotId, list);
        }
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
        if (staging.disposers.length > 0) {
            this.disposers.set(staging.extensionId, staging.disposers);
        }
        this.emit();
    }

    private removePluginContributions(extensionId: string) {
        const oldDisposers = this.disposers.get(extensionId);
        if (oldDisposers) {
            for (let i = oldDisposers.length - 1; i >= 0; i--) {
                try {
                    oldDisposers[i]();
                } catch {
                    // 单个清理函数失败不阻塞其余资源回收。
                }
            }
            this.disposers.delete(extensionId);
        }

        for (const [slotId, list] of this.slots.entries()) {
            const next = list.filter((item) => item.extensionId !== extensionId);
            if (next.length > 0) this.slots.set(slotId, next);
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
    }

    disposeAll() {
        const ids = Array.from(this.pluginInfos.keys());
        for (const id of ids) {
            this.removePluginContributions(id);
        }
        this.pluginInfos.clear();
        this.hiddenSlots.clear();
        this.menuRequest = null;
        this.emit();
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
        const visible = raw.filter((item) => !hidden?.has(item.id));
        visible.sort(
            (a, b) =>
                (a.order ?? 100) - (b.order ?? 100) ||
                a.priority - b.priority ||
                a.id.localeCompare(b.id),
        );
        return visible;
    }

    isTargetHidden(targetId: string): boolean {
        if (this.safeMode) return false;
        return (this.hides.get(targetId)?.length ?? 0) > 0;
    }

    /**
     * 解析目标组件：default -> unique replace -> modifyProps -> wrap (优先级小在外层)。
     * 按 (targetId, revision) 缓存复合组件引用，避免每次渲染重建组件类型导致表单失焦。
     */
    resolveComponent<P extends object>(
        targetId: string,
        defaultComponent: ComponentType<P>,
    ): {
        component: ComponentType<P> | null;
        hidden: boolean;
        ownerId?: string;
        ownerVersion?: string;
    } {
        if (this.safeMode) {
            return { component: defaultComponent, hidden: false };
        }
        if (this.isTargetHidden(targetId)) {
            return { component: null, hidden: true };
        }
        const repls = this.replacements.get(targetId) ?? [];
        const wraps = this.wrappers.get(targetId) ?? [];
        const mods = this.propsModifiers.get(targetId) ?? [];
        if (repls.length === 0 && wraps.length === 0 && mods.length === 0) {
            return { component: defaultComponent, hidden: false };
        }

        const baseErased = defaultComponent as unknown as ErasedComponent;
        const cached = this.resolvedCache.get(targetId);
        if (cached && cached.rev === this.componentRevision && cached.base === baseErased) {
            return {
                component: cached.component as unknown as ComponentType<P>,
                hidden: false,
                ownerId: cached.ownerId,
                ownerVersion: cached.ownerVersion,
            };
        }

        let Current: ErasedComponent = repls[0]?.component ?? baseErased;
        let ownerId = repls[0]?.extensionId;
        let ownerVersion = repls[0]?.extensionVersion;

        if (mods.length > 0) {
            const Inner = Current;
            const modSnapshot = mods.slice();
            Current = function PropsModifiedBoundary(props: Record<string, unknown>) {
                let nextProps = props;
                for (const mod of modSnapshot) {
                    nextProps = mod.mapper(nextProps);
                }
                return createElement(Inner, nextProps);
            };
            ownerId = ownerId ?? modSnapshot[0].extensionId;
        }

        // wrap 优先级数值小的在外层，因此从内层（末尾）向最外层（0）依次套包。
        for (let i = wraps.length - 1; i >= 0; i--) {
            const wrapper = wraps[i];
            const Next = Current;
            Current = wrapper.factory(Next);
            ownerId = wrapper.extensionId;
            ownerVersion = wrapper.extensionVersion;
        }

        this.resolvedCache.set(targetId, {
            rev: this.componentRevision,
            base: baseErased,
            component: Current,
            ownerId,
            ownerVersion,
        });
        return {
            component: Current as unknown as ComponentType<P>,
            hidden: false,
            ownerId,
            ownerVersion,
        };
    }
}

export const extensionRegistry = new ExtensionRegistry();
