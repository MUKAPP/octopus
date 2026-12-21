import {
    type ReactNode,
    useCallback,
    useEffect,
    useLayoutEffect,
    useMemo,
    useRef,
    useState,
} from 'react';
import { Loader2 } from 'lucide-react';
import { useTranslations } from 'use-intl';
import { useWindowVirtualizer } from '@tanstack/react-virtual';

const BREAKPOINTS = {
    sm: 640,
    md: 768,
    // containerWidth 测量的是滚动容器自身的 clientWidth（AppShell 在 max-w-6xl=1152px 下扣除侧边导航与内边距后上限约 996px），并非视口宽度。
    lg: 960,
    xl: 1280, '2xl': 1536,
} as const;

type Breakpoint = keyof typeof BREAKPOINTS;
type ResponsiveColumns = Partial<Record<Breakpoint | 'default', number>>;

interface VirtualizedGridProps<T> {
    items: T[];
    layout?: 'grid' | 'list';
    columns: ResponsiveColumns;
    estimateItemHeight: number;
    gap?: number;
    overscan?: number;
    getItemKey: (item: T, index: number) => string | number;
    renderItem: (item: T, index: number) => ReactNode;
    emptyState?: ReactNode;
    isLoading?: boolean;
    footer?: ReactNode;
    onReachEnd?: () => void;
    reachEndEnabled?: boolean;
    reachEndOffset?: number;
}

function getColumnsForWidth(
    width: number,
    columns: ResponsiveColumns,
): number {
    if (width >= BREAKPOINTS['2xl'] && columns['2xl'] !== undefined) return columns['2xl'];
    if (width >= BREAKPOINTS.xl && columns.xl !== undefined) return columns.xl;
    if (width >= BREAKPOINTS.lg && columns.lg !== undefined) return columns.lg;
    if (width >= BREAKPOINTS.md && columns.md !== undefined) return columns.md;
    if (width >= BREAKPOINTS.sm && columns.sm !== undefined) return columns.sm;
    return columns.default ?? 1;
}

export function VirtualizedGrid<T>({
    items,
    layout = 'grid',
    columns,
    estimateItemHeight,
    gap = 16,
    overscan = 4,
    getItemKey,
    renderItem,
    emptyState = null,
    isLoading = false,
    footer = null,
    onReachEnd,
    reachEndEnabled = false,
    reachEndOffset = 1,
}: VirtualizedGridProps<T>) { 'use no memo';

    const t = useTranslations('common');

    const [containerWidth, setContainerWidth] = useState(() =>
        typeof window === 'undefined' ? 1024 : window.innerWidth
    );
    const [scrollMargin, setScrollMargin] = useState(0);
    const containerRef = useRef<HTMLDivElement | null>(null);
    const reachEndTriggeredRef = useRef(false);

    const updateMetrics = useCallback(() => {
        const el = containerRef.current;
        if (!el) return;
        const nextWidth = el.clientWidth;
        setContainerWidth((prev) => (prev === nextWidth ? prev : nextWidth));
        const nextMargin = Math.max(0, Math.round(el.getBoundingClientRect().top + window.scrollY));
        setScrollMargin((prev) => (prev === nextMargin ? prev : nextMargin));
    }, []);

    useLayoutEffect(() => {
        updateMetrics();
    }, [updateMetrics]);

    useEffect(() => {
        const el = containerRef.current;
        if (!el) return;

        updateMetrics();

        const handleResize = () => updateMetrics();
        window.addEventListener('resize', handleResize);
        window.visualViewport?.addEventListener('resize', handleResize);

        if (typeof ResizeObserver === 'undefined') {
            return () => {
                window.removeEventListener('resize', handleResize);
                window.visualViewport?.removeEventListener('resize', handleResize);
            };
        }
        const observer = new ResizeObserver(updateMetrics);
        observer.observe(el);
        const main = el.closest('main');
        const header = main?.querySelector('header');
        if (header) observer.observe(header);
        if (el.parentElement && el.parentElement !== main) {
            observer.observe(el.parentElement);
        }

        const mutationObserver = el.parentElement
            ? new MutationObserver(updateMetrics)
            : null;
        if (mutationObserver && el.parentElement) {
            mutationObserver.observe(el.parentElement, { childList: true });
        }

        return () => {
            observer.disconnect();
            mutationObserver?.disconnect();
            window.removeEventListener('resize', handleResize);
            window.visualViewport?.removeEventListener('resize', handleResize);
        };
    }, [updateMetrics]);

    const columnCount = useMemo(() => {
        if (layout === 'list') return 1;
        return Math.max(1, getColumnsForWidth(containerWidth, columns));
    }, [layout, containerWidth, columns]);

    const itemRowCount = useMemo(
        () => (items.length === 0 ? 0 : Math.ceil(items.length / columnCount)),
        [items.length, columnCount]
    );
    const hasFooterRow = footer !== null;
    const rowCount = itemRowCount + (hasFooterRow ? 1 : 0);
    const getVirtualRowKey = useCallback((rowIndex: number) => {
        if (hasFooterRow && rowIndex === itemRowCount) {
            return '__virtual-footer__';
        }

        const rowStartIndex = rowIndex * columnCount;
        const firstItem = items[rowStartIndex];
        if (!firstItem) return `row-empty-${rowIndex}`;

        // Keep row keys stable across prepend/append updates (especially log stream updates),
        // otherwise virtualizer measurements are constantly invalidated and spacing falls back to estimates.
        return `row-${String(getItemKey(firstItem, rowStartIndex))}`;
    }, [hasFooterRow, itemRowCount, columnCount, items, getItemKey]);

    const retainedRowSizesRef = useRef(new Map<string, number>());

    const rowVirtualizer = useWindowVirtualizer({
        count: rowCount,
        scrollMargin,
        getItemKey: getVirtualRowKey,
        estimateSize: (index) => retainedRowSizesRef.current.get(getVirtualRowKey(index)) ?? estimateItemHeight + gap,
        // Use layout height (not transformed visual height) to avoid scale-animation
        // shrinking measurements during page enter transitions.
        measureElement: (element) =>
            element instanceof HTMLElement
                ? element.offsetHeight
                : element.getBoundingClientRect().height,
        overscan,
    });

    const previousRowKeysRef = useRef(new Set<string>());
    useEffect(() => {
        const rowKeys = new Set(Array.from({ length: rowCount }, (_, index) => getVirtualRowKey(index)));
        const removedRows = [...previousRowKeysRef.current].some((key) => !rowKeys.has(key));
        previousRowKeysRef.current = rowKeys;
        if (!removedRows) return;

        // 清除旧 key，同时保留现存行的高度，避免离屏行回落估计值导致滚动跳动。
        retainedRowSizesRef.current = new Map(rowVirtualizer.measurementsCache
            .filter((item) => rowKeys.has(String(item.key)))
            .map((item) => [String(item.key), item.size]));
        rowVirtualizer.measure();
        // measure() 通知 React 后异步渲染；先同步重建尺寸，再测量仍挂载的节点。
        rowVirtualizer.getTotalSize();
        rowVirtualizer.elementsCache.forEach((element) => {
            if (element.isConnected) rowVirtualizer.measureElement(element);
        });
    }, [getVirtualRowKey, rowCount, rowVirtualizer]);

    const virtualRows = rowVirtualizer.getVirtualItems();

    useEffect(() => {
        if (!onReachEnd || !reachEndEnabled || itemRowCount === 0) return;

        const lastVirtualIndex = virtualRows.length > 0 ? virtualRows[virtualRows.length - 1]!.index : -1;
        const triggerIndex = Math.max(0, itemRowCount - 1 - reachEndOffset);
        if (lastVirtualIndex < triggerIndex) {
            reachEndTriggeredRef.current = false;
            return;
        }
        if (reachEndTriggeredRef.current) return;

        reachEndTriggeredRef.current = true;
        onReachEnd();
    }, [onReachEnd, reachEndEnabled, itemRowCount, reachEndOffset, virtualRows]);

    const appliedScrollMargin = rowVirtualizer.options.scrollMargin;

    return (
        <div ref={containerRef} className="relative flex w-full flex-1 flex-col">
            {isLoading && items.length === 0 ? (
                <div className="flex flex-1 items-center justify-center px-4 pb-nav-clearance md:pb-[calc(1rem+var(--safe-area-bottom))]">
                    <Loader2 className="size-8 animate-spin motion-reduce:animate-none text-muted-foreground" role="status" aria-label={t('loading')} />
                </div>
            ) : rowCount === 0 ? (
                <div className="flex flex-1 items-center justify-center px-4 pb-nav-clearance md:pb-[calc(1rem+var(--safe-area-bottom))]">
                    {emptyState}
                </div>
            ) : (
                <>
                <div className="relative w-full" style={{ height: `${rowVirtualizer.getTotalSize()}px` }}>
                    {virtualRows.map((virtualRow) => {
                        const rowTop = virtualRow.start - appliedScrollMargin;

                        if (hasFooterRow && virtualRow.index === itemRowCount) {
                            return (
                                <div
                                    key={virtualRow.key}
                                    data-index={virtualRow.index}
                                    ref={rowVirtualizer.measureElement}
                                    className="absolute left-0 top-0 w-full"
                                    style={{
                                        transform: `translateY(${rowTop}px)`,
                                    }}
                                >
                                    {footer}
                                </div>
                            );
                        }

                        const rowStartIndex = virtualRow.index * columnCount;
                        const rowEndIndex = Math.min(rowStartIndex + columnCount, items.length);
                        const rowItems = items.slice(rowStartIndex, rowEndIndex);
                        const rowPaddingBottom = virtualRow.index === itemRowCount - 1 && !hasFooterRow ? 0 : gap;

                        return (
                            <div
                                key={virtualRow.key}
                                data-index={virtualRow.index}
                                ref={rowVirtualizer.measureElement}
                                className="absolute left-0 top-0 w-full"
                                style={{
                                    transform: `translateY(${rowTop}px)`,
                                }}
                            >
                                <div
                                    className="grid"
                                    style={{
                                        gridTemplateColumns: `repeat(${columnCount}, minmax(0, 1fr))`,
                                        gap: `${gap}px`,
                                        paddingBottom: `${rowPaddingBottom}px`,
                                    }}
                                >
                                    {rowItems.map((item, columnIndex) => {
                                        const itemIndex = rowStartIndex + columnIndex;
                                        return (
                                            <div key={String(getItemKey(item, itemIndex))} className="min-w-0">
                                                {renderItem(item, itemIndex)}
                                            </div>
                                        );
                                    })}
                                </div>
                            </div>
                        );
                    })}
                </div>
                <div
                    aria-hidden="true"
                    className="h-nav-clearance md:h-[calc(1rem+var(--safe-area-bottom))]"
                />
                </>
            )}
        </div>
    );
}
