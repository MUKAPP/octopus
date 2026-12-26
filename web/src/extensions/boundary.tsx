import { Component, type ComponentType, type ReactNode } from 'react';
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

    static getDerivedStateFromError(error: Error): ErrorBoundaryState {
        return { hasError: true, error };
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

/**
 * 宿主组件边界：支持 L3 replace / wrap / modifyProps / hide / remove，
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
    const rev = useExtensionRevision();
    let resolved: ReturnType<typeof extensionRegistry.resolveComponent<P>>;
    let resolveError: Error | null = null;
    try {
        resolved = extensionRegistry.resolveComponent(id, DefaultComponent);
    } catch (error) {
        resolveError = error instanceof Error ? error : new Error(String(error));
        resolved = { component: DefaultComponent, hidden: false };
    }

    if (resolved.hidden || !resolved.component) {
        return null;
    }

    const ActiveComponent = resolved.component;
    const isCustomized = ActiveComponent !== DefaultComponent;
    if (resolveError) {
        const fallback = (
            <div className="contents">
                <div role="alert" className="mb-2 rounded-xl border border-destructive/40 bg-destructive/10 px-3 py-1.5 text-xs text-destructive">
                    {id} failed to load; reverted to built-in view.
                </div>
                <DefaultComponent {...componentProps} />
            </div>
        );
        return wrapElement ? (
            <div data-octopus-id={id} data-octopus-instance={instanceId} className={wrapperClassName}>{fallback}</div>
        ) : fallback;
    }
    const content = isCustomized ? (
        <ExtensionErrorBoundary
            resetKey={`${id}-${rev}`}
            fallback={
                <div className="contents">
                    <div
                        role="alert"
                        className="mb-2 rounded-xl border border-destructive/40 bg-destructive/10 px-3 py-1.5 text-xs text-destructive"
                    >
                        {resolved.ownerId ?? id}
                        {resolved.ownerVersion ? ` @ ${resolved.ownerVersion}` : ''} failed to render; reverted to built-in view.
                    </div>
                    <DefaultComponent {...componentProps} />
                </div>
            }
        >
            <ActiveComponent {...componentProps} />
        </ExtensionErrorBoundary>
    ) : (
        <DefaultComponent {...componentProps} />
    );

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
                        fallback={
                            <div className="rounded-lg border border-destructive/30 bg-destructive/5 px-2 py-1 text-xs text-destructive">
                                {item.extensionId} slot error
                            </div>
                        }
                    >
                        <Comp {...context} />
                    </ExtensionErrorBoundary>
                );
            })}
        </div>
    );
}
