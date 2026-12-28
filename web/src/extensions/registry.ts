import type { ComponentType, ReactNode } from 'react';
import type { LucideIcon } from 'lucide-react';
import { createElement } from 'react';
import { DEPRECATED_TARGET_ALIASES } from './metadata';

export interface TargetMetadata {
    id: string;
    type: 'layout' | 'page' | 'component' | 'action';
    propsVersion: number;
    propsSchema?: Record<string, string>;
    description?: string;
    allowedOps?: Array<'replace' | 'wrap' | 'decorate' | 'modifyProps' | 'hide' | 'remove' | 'disable'>;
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
    disabled?: boolean;
    disabledBy?: string;
    disabledReason?: string;
    decoratedBy?: string[];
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

export interface DecoratorEntry {
    extensionId: string;
    extensionVersion: string;
    priority: number;
    decorator: (element: ReactNode, props: Record<string, unknown>) => ReactNode;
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

export interface TargetDisableEntry {
    extensionId: string;
    reason?: string;
}

export interface TargetMigrationWarning {
    extensionId: string;
    deprecatedId: string;
    replacement: string;
    sinceVersion: string;
    note?: string;
}

export interface KeyBindingEntry {
    id: string;
    extensionId: string;
    priority: number;
    combo: string;
    normalizedCombo: string;
    handler: (event: KeyboardEvent) => void;
}

export interface KeyBindingConflictInfo {
    combo: string;
    winnerExtensionId: string;
    competitors: Array<{ extensionId: string; priority: number }>;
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
    decoratedBy: string[];
    hiddenBy?: string;
    disabledBy?: string;
    disabledReason?: string;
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

function normalizeKeyCombo(combo: string): string {
    const tokens = combo
        .toLowerCase()
        .split('+')
        .map((p) => p.trim())
        .filter(Boolean);
    if (tokens.length === 0) return '';
    const key = tokens[tokens.length - 1];
    const mods = new Set<string>();
    for (const token of tokens.slice(0, -1)) {
        if (token === 'control' || token === 'ctrl') mods.add('ctrl');
        else if (token === 'cmd' || token === 'meta') mods.add('meta');
        else if (token === 'alt' || token === 'option') mods.add('alt');
        else if (token === 'shift') mods.add('shift');
    }
    const orderedMods = ['ctrl', 'meta', 'alt', 'shift'].filter((m) => mods.has(m));
    return [...orderedMods, key].join('+');
}

function matchesNormalizedCombo(event: KeyboardEvent, normalizedCombo: string): boolean {
    if (!normalizedCombo) return false;
    const parts = normalizedCombo.split('+');
    const key = parts[parts.length - 1];
    const needCtrl = parts.includes('ctrl');
    const needMeta = parts.includes('meta');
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

interface StagingRecord {
    extensionId: string;
    extensionVersion: string;
    slots: SlotContribution[];
    hiddenSlots: Array<{ slotId: string; itemId: string }>;
    pages: ExtensionPageDefinition[];
    actions: ExtensionActionDefinition[];
    replacements: Array<{ targetId: string; entry: ReplacementEntry }>;
    wrappers: Array<{ targetId: string; entry: WrapperEntry }>;
    decorators: Array<{ targetId: string; entry: DecoratorEntry }>;
    propsModifiers: Array<{ targetId: string; entry: PropsModifierEntry }>;
    hides: Array<{ targetId: string; entry: TargetHideEntry }>;
    disables: Array<{ targetId: string; entry: TargetDisableEntry }>;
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
    private decorators = new Map<string, DecoratorEntry[]>();
    private propsModifiers = new Map<string, PropsModifierEntry[]>();
    private hides = new Map<string, TargetHideEntry[]>();
    private disables = new Map<string, TargetDisableEntry[]>();
    private targetWarnings = new Map<string, TargetMigrationWarning>();
    private cachedTargetWarnings: TargetMigrationWarning[] = [];
    private keyBindings = new Map<string, KeyBindingEntry[]>();
    private keyListenerAttached = false;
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

    resolveTargetId(id: string, extensionId?: string): string {
        const alias = DEPRECATED_TARGET_ALIASES[id];
        if (!alias) return id;
        if (extensionId) {
            const key = `${extensionId}:${id}`;
            if (!this.targetWarnings.has(key)) {
                this.targetWarnings.set(key, {
                    extensionId,
                    deprecatedId: id,
                    replacement: alias.replacement,
                    sinceVersion: alias.sinceVersion,
                    note: alias.note,
                });
                this.cachedTargetWarnings = Array.from(this.targetWarnings.values());
                console.warn(
                    `[Octopus Extensions] Extension "${extensionId}" references deprecated target "${id}" (since v${alias.sinceVersion}). Migrate to "${alias.replacement}".`,
                );
            }
        }
        return alias.replacement;
    }

    getTargetWarnings = (): TargetMigrationWarning[] => {
        return this.cachedTargetWarnings;
    };

    hasTarget(id: string): boolean {
        const resolved = this.resolveTargetId(id);
        return this.targets.has(resolved) || this.slotMetadata.has(resolved);
    }

    original(id: string): ErasedComponent | undefined {
        const resolved = this.resolveTargetId(id);
        return this.targets.get(resolved)?.original;
    }

    listTargets(): TargetRuntimeInfo[] {
        const out: TargetRuntimeInfo[] = [];
        for (const meta of this.targets.values()) {
            const repls = this.safeMode ? [] : this.replacements.get(meta.id) ?? [];
            const wraps = this.safeMode ? [] : this.wrappers.get(meta.id) ?? [];
            const decs = this.safeMode ? [] : this.decorators.get(meta.id) ?? [];
            const hidden = this.safeMode ? [] : this.hides.get(meta.id) ?? [];
            const disabled = this.safeMode ? [] : this.disables.get(meta.id) ?? [];
            out.push({
                id: meta.id,
                type: meta.type,
                propsVersion: meta.propsVersion,
                propsSchema: { ...meta.propsSchema },
                description: meta.description,
                allowedOps: meta.allowedOps ?? ['replace', 'wrap', 'decorate', 'modifyProps', 'hide', 'remove', 'disable'],
                replacedBy: repls[0]?.extensionId,
                wrappedBy: wraps.map((w) => w.extensionId),
                decoratedBy: decs.map((d) => d.extensionId),
                hiddenBy: hidden[0]?.extensionId,
                disabledBy: disabled[0]?.extensionId,
                disabledReason: disabled[0]?.reason,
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
                wrappedBy: [], decoratedBy: [], modifiedBy: [],
                contributors: items.map(({ id, extensionId, extensionVersion, priority, order }) => ({ id, extensionId, extensionVersion, priority, order })),
            });
        }
        return out.sort((a, b) => a.id.localeCompare(b.id));
    }

    private handleGlobalKeyDown = (event: KeyboardEvent) => {
        if (this.safeMode || event.isComposing) return;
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
        for (const [normalizedCombo, entries] of this.keyBindings.entries()) {
            if (entries.length === 0) continue;
            if (matchesNormalizedCombo(event, normalizedCombo)) {
                const winner = entries[0];
                event.preventDefault();
                winner.handler(event);
                return;
            }
        }
    };

    private syncKeyListener() {
        if (typeof window === 'undefined') return;
        let hasAny = false;
        for (const entries of this.keyBindings.values()) {
            if (entries.length > 0) {
                hasAny = true;
                break;
            }
        }
        if (hasAny && !this.keyListenerAttached) {
            window.addEventListener('keydown', this.handleGlobalKeyDown);
            this.keyListenerAttached = true;
        } else if (!hasAny && this.keyListenerAttached) {
            window.removeEventListener('keydown', this.handleGlobalKeyDown);
            this.keyListenerAttached = false;
        }
    }

    registerKeyBinding(entry: Omit<KeyBindingEntry, 'normalizedCombo'>): () => void {
        const normalizedCombo = normalizeKeyCombo(entry.combo);
        if (!normalizedCombo) return () => {};
        const fullEntry: KeyBindingEntry = { ...entry, normalizedCombo };
        const list = [...(this.keyBindings.get(normalizedCombo) ?? []), fullEntry].sort(
            (a, b) => a.priority - b.priority || a.extensionId.localeCompare(b.extensionId),
        );
        this.keyBindings.set(normalizedCombo, list);
        this.syncKeyListener();
        this.emitUI();
        return () => {
            const current = this.keyBindings.get(normalizedCombo);
            if (!current) return;
            const next = current.filter((item) => item.id !== fullEntry.id);
            if (next.length > 0) this.keyBindings.set(normalizedCombo, next);
            else this.keyBindings.delete(normalizedCombo);
            this.syncKeyListener();
            this.emitUI();
        };
    }

    listKeyBindingConflicts(): KeyBindingConflictInfo[] {
        const out: KeyBindingConflictInfo[] = [];
        for (const [combo, entries] of this.keyBindings.entries()) {
            if (entries.length === 0) continue;
            out.push({
                combo,
                winnerExtensionId: entries[0].extensionId,
                competitors: entries.map((e) => ({ extensionId: e.extensionId, priority: e.priority })),
            });
        }
        return out.sort((a, b) => a.combo.localeCompare(b.combo));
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
            decorators: [],
            propsModifiers: [],
            hides: [],
            disables: [],
            resources: new ExtensionResources(),
        };
    }

    /** 原子发布插件暂存贡献；若存在未仲裁的双插件 replace 冲突则直接抛错并回滚暂存。 */
    commitStaging(staging: StagingRecord, requiredTargets?: string[]): void {
        if (requiredTargets) {
            for (const rawTargetId of requiredTargets) {
                const targetId = this.resolveTargetId(rawTargetId, staging.extensionId);
                if (!this.hasTarget(targetId)) {
                    throw new Error(`Required target "${rawTargetId}" is not registered`);
                }
            }
        }
        const resolveStagingTarget = <T extends { targetId: string }>(items: T[]) =>
            items.map((item) => ({ ...item, targetId: this.resolveTargetId(item.targetId, staging.extensionId) }));

        const replacements = resolveStagingTarget(staging.replacements);
        const wrappers = resolveStagingTarget(staging.wrappers);
        const decorators = resolveStagingTarget(staging.decorators);
        const propsModifiers = resolveStagingTarget(staging.propsModifiers);
        const hides = resolveStagingTarget(staging.hides);
        const disables = resolveStagingTarget(staging.disables);

        const validateUnique = (ids: string[], kind: string) => {
            if (new Set(ids).size !== ids.length) throw new Error(`Duplicate ${kind} in extension "${staging.extensionId}"`);
        };
        validateUnique(replacements.map((item) => item.targetId), 'replacement');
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
            ['replace', replacements],
            ['wrap', wrappers],
            ['decorate', decorators],
            ['modifyProps', propsModifiers],
            ['disable', disables],
            ...hides.map((item) => [item.entry.mode, [item]] as const),
        ] as const) {
            for (const item of items) {
                const meta = this.targets.get(item.targetId);
                if (this.slotMetadata.has(item.targetId)) throw new Error(`Target "${item.targetId}" is a slot; use add`);
                if (meta?.allowedOps && !meta.allowedOps.includes(op)) throw new Error(`Operation "${op}" is not allowed on "${item.targetId}"`);
            }
        }
        for (const item of replacements) {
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

        this.removePluginContributions(staging.extensionId, true);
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
        for (const item of replacements) {
            const list = [...(this.replacements.get(item.targetId) ?? []), item.entry].sort(
                (a, b) => a.priority - b.priority || a.extensionId.localeCompare(b.extensionId),
            );
            this.replacements.set(item.targetId, list);
        }
        for (const item of wrappers) {
            const list = [...(this.wrappers.get(item.targetId) ?? []), item.entry].sort(
                (a, b) => a.priority - b.priority || a.extensionId.localeCompare(b.extensionId),
            );
            this.wrappers.set(item.targetId, list);
        }
        for (const item of decorators) {
            const list = [...(this.decorators.get(item.targetId) ?? []), item.entry].sort(
                (a, b) => a.priority - b.priority || a.extensionId.localeCompare(b.extensionId),
            );
            this.decorators.set(item.targetId, list);
        }
        for (const item of propsModifiers) {
            const list = [...(this.propsModifiers.get(item.targetId) ?? []), item.entry].sort(
                (a, b) => a.priority - b.priority || a.extensionId.localeCompare(b.extensionId),
            );
            this.propsModifiers.set(item.targetId, list);
        }
        for (const item of hides) {
            const list = [...(this.hides.get(item.targetId) ?? []), item.entry];
            this.hides.set(item.targetId, list);
        }
        for (const item of disables) {
            const list = [...(this.disables.get(item.targetId) ?? []), item.entry];
            this.disables.set(item.targetId, list);
        }
        // 挂载后的组件仍能通过 SDK 注册清理函数，即便 setup 没有创建资源。
        this.resources.set(staging.extensionId, staging.resources);
        this.emit();
        this.emitUI();
    }

    private removePluginContributions(extensionId: string, preserveWarnings = false) {
        this.resources.get(extensionId)?.dispose();
        this.resources.delete(extensionId);
        if (!preserveWarnings) {
            let removedWarning = false;
            for (const [key, warn] of this.targetWarnings.entries()) {
                if (warn.extensionId === extensionId) {
                    this.targetWarnings.delete(key);
                    removedWarning = true;
                }
            }
            if (removedWarning) {
                this.cachedTargetWarnings = Array.from(this.targetWarnings.values());
            }
        }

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
        for (const [targetId, list] of this.decorators.entries()) {
            const next = list.filter((d) => d.extensionId !== extensionId);
            if (next.length > 0) this.decorators.set(targetId, next);
            else this.decorators.delete(targetId);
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
        for (const [targetId, list] of this.disables.entries()) {
            const next = list.filter((d) => d.extensionId !== extensionId);
            if (next.length > 0) this.disables.set(targetId, next);
            else this.disables.delete(targetId);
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
        this.targetWarnings.clear();
        this.cachedTargetWarnings = [];
        this.keyBindings.clear();
        this.syncKeyListener();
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
        const resolved = this.resolveTargetId(targetId);
        return (this.hides.get(resolved)?.length ?? 0) > 0;
    }

    isTargetDisabled(targetId: string): boolean {
        if (this.safeMode) return false;
        const resolved = this.resolveTargetId(targetId);
        return (this.disables.get(resolved)?.length ?? 0) > 0;
    }

    /**
     * 解析目标组件：default -> unique replace -> modifyProps (+ disable) -> decorate -> wrap (优先级小在外层)。
     * 仅包装链变更时重建类型。属性修改与装饰使用稳定桥接组件，无关修订不会卸载编辑子树。
     */
    resolveComponent<P extends object>(
        targetId: string,
        defaultComponent: ComponentType<P>,
    ): ComponentResolution<P> {
        if (this.safeMode) {
            return { component: defaultComponent, hidden: false };
        }
        const resolvedId = this.resolveTargetId(targetId);
        if (this.isTargetHidden(resolvedId)) {
            return { component: null, hidden: true };
        }
        const repls = this.replacements.get(resolvedId) ?? [];
        const wraps = this.wrappers.get(resolvedId) ?? [];
        const decs = this.decorators.get(resolvedId) ?? [];
        const mods = this.propsModifiers.get(resolvedId) ?? [];
        const dis = this.disables.get(resolvedId) ?? [];
        const baseErased = defaultComponent as unknown as ErasedComponent;
        const cached = this.resolvedCache.get(resolvedId);
        const owner = wraps[0] ?? repls[0];
        const ownership = {
            ownerId: owner?.extensionId ?? mods[0]?.extensionId ?? decs[0]?.extensionId ?? dis[0]?.extensionId,
            ownerVersion: owner?.extensionVersion ?? decs[0]?.extensionVersion,
            decoratedBy: decs.map((d) => d.extensionId),
            disabled: dis.length > 0,
            disabledBy: dis[0]?.extensionId,
            disabledReason: dis[0]?.reason,
        };
        if (cached?.base === baseErased && cached.wrappers.length === wraps.length && cached.wrappers.every((entry, i) => entry === wraps[i])) {
            return { ...cached.result, ...ownership } as unknown as ComponentResolution<P>;
        }

        const replacements = this.replacements;
        const propsModifiers = this.propsModifiers;
        const decorators = this.decorators;
        const disables = this.disables;
        const modified = cached?.base === baseErased ? cached.modified : function PropsModifiedBoundary(props: Record<string, unknown>) {
            const activeDisables = disables.get(resolvedId) ?? [];
            let nextProps = props;
            if (activeDisables.length > 0) {
                nextProps = {
                    ...nextProps,
                    disabled: true,
                    extensionDisabledReason: activeDisables[0]?.reason,
                };
            }
            for (const mod of propsModifiers.get(resolvedId) ?? []) nextProps = mod.mapper(nextProps);
            const Inner = replacements.get(resolvedId)?.[0]?.component ?? baseErased;
            let element: ReactNode = createElement(Inner, nextProps);
            const activeDecorators = decorators.get(resolvedId) ?? [];
            for (let i = activeDecorators.length - 1; i >= 0; i--) {
                element = activeDecorators[i].decorator(element, nextProps);
            }
            return element;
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
        this.resolvedCache.set(resolvedId, { base: baseErased, modified, wrappers: wraps.slice(), result });
        return result as unknown as ComponentResolution<P>;
    }
}

export const extensionRegistry = new ExtensionRegistry();
