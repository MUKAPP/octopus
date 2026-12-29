import { Component, type ComponentType, type ReactNode } from 'react';
import { useTranslations } from 'use-intl';
import { extensionRegistry } from './registry';
import { useExtensionRevision } from './use-revision';

interface ErrorBoundaryProps {
    children: ReactNode;
    fallback: ReactNode | ((error: Error) => ReactNode);
    resetKey?: string | number;
    label?: string;
}

interface ErrorBoundaryState {
    hasError: boolean;
    error: Error | null;
}

export class ExtensionErrorBoundary extends Component<ErrorBoundaryProps, ErrorBoundaryState> {
    state: ErrorBoundaryState = { hasError: false, error: null };

    static getDerivedStateFromError(error: unknown): ErrorBoundaryState {
        return { hasError: true, error: error instanceof Error ? error : new Error('Extension render failed') };
    }

    componentDidUpdate(prevProps: ErrorBoundaryProps) {
        if (this.state.hasError && prevProps.resetKey !== this.props.resetKey) {
            this.setState({ hasError: false, error: null });
        }
    }

    componentDidCatch() {
        // 局部故障不向外冒泡，避免单个扩展破坏宿主页面。
    }

    render() {
        if (this.state.hasError && this.state.error) {
            if (typeof this.props.fallback === 'function') {
                return this.props.fallback(this.state.error);
            }
            return this.props.fallback;
        }
        return this.props.children;
    }
}

function BuiltinFallback({ owner, children }: { owner: string; children: ReactNode }) {
    const t = useTranslations('extensions');
    return (
        <div className="contents">
            <div role="alert" className="mb-2 rounded-xl border border-destructive/40 bg-destructive/10 px-3 py-1.5 text-xs text-destructive">
                {t('componentFallback', { owner })}
            </div>
            {children}
        </div>
    );
}

function SlotFallback({ owner }: { owner: string }) {
    const t = useTranslations('extensions');
    return (
        <div className="rounded-lg border border-destructive/30 bg-destructive/5 px-2 py-1 text-xs text-destructive">
            {t('slotFallback', { owner })}
        </div>
    );
}

/**
 * 宿主组件边界：支持 L3 replace / wrap / decorate / modifyProps / hide / remove / disable，
 * 并在扩展渲染报错时回退到未经包装的内置默认实现。
 */
export function ExtensionBoundary<P extends object>({
    id,
    instanceId,
    defaultComponent: DefaultComponent,
    componentProps,
    wrapperClassName,
    wrapElement = false,
}: {
    id: string;
    instanceId?: string;
    defaultComponent: ComponentType<P>;
    componentProps: P;
    wrapperClassName?: string;
    wrapElement?: boolean;
}) {
    'use no memo'; // resolveComponent 已按注册表修订缓存，不能只按组件与 ID 缓存。
    const rev = useExtensionRevision();
    const resolved = extensionRegistry.resolveComponent(id, DefaultComponent);
    if (resolved.hidden || !resolved.component) {
        return null;
    }

    const ActiveComponent = resolved.component;
    let content = <DefaultComponent {...componentProps} />;
    if (resolved.failed || ActiveComponent !== DefaultComponent) {
        const owner = resolved.ownerId ?? id;
        const fallback = (
            <BuiltinFallback owner={resolved.ownerVersion ? `${owner} @ ${resolved.ownerVersion}` : owner}>
                {content}
            </BuiltinFallback>
        );
        content = resolved.failed ? fallback : (
            <ExtensionErrorBoundary resetKey={`${id}-${rev}`} fallback={fallback}>
                <ActiveComponent {...componentProps} />
            </ExtensionErrorBoundary>
        );
    }

    if (resolved.disabled) {
        content = (
            <div
                inert
                aria-disabled="true"
                data-octopus-disabled-by={resolved.disabledBy}
                title={resolved.disabledReason}
                className="pointer-events-none select-none opacity-50"
            >
                {content}
            </div>
        );
    }

    if (!wrapElement) {
        return content;
    }
    return (
        <div
            data-octopus-id={id}
            data-octopus-instance={instanceId}
            className={wrapperClassName}
        >
            {content}
        </div>
    );
}

/** 区域默认只透传子树。original 与实际渲染使用同一实现，不回调边界自身。 */
export function BuiltinRegion({ children }: { children: ReactNode }) {
    return <>{children}</>;
}

export function ExtensionRegion({ id, instanceId, context, children, className = 'contents' }: {
    id: string;
    className?: string;
    instanceId?: string;
    context?: Record<string, unknown>;
    children: ReactNode;
}) {
    return (
        <ExtensionBoundary id={id} instanceId={instanceId} wrapElement wrapperClassName={className}
            defaultComponent={BuiltinRegion} componentProps={{ ...context, children }} />
    );
}

/** L1/L2 插槽渲染器：每个扩展贡献项都带独立错误边界。 */
export function ExtensionSlot({
    id,
    context = {},
    className,
}: {
    id: string;
    context?: Record<string, unknown>;
    className?: string;
}) {
    'use no memo'; // 同一插槽的贡献和顺序会随注册表修订变化。
    const rev = useExtensionRevision();
    const items = extensionRegistry.getSlotItems(id);
    if (items.length === 0) return null;

    return (
        <div data-octopus-slot={id} className={className}>
            {items.map((item) => {
                const Comp = item.component;
                return (
                    <ExtensionErrorBoundary
                        key={`${item.extensionId}-${item.id}`}
                        resetKey={`${item.extensionId}-${rev}`}
                        fallback={<SlotFallback owner={item.extensionId} />}
                    >
                        <Comp {...context} />
                    </ExtensionErrorBoundary>
                );
            })}
        </div>
    );
}
