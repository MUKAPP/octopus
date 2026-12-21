import { ArrowDownZA, ArrowUpAZ, Clock3, LayoutGrid, List, Plus, Search, SlidersHorizontal, X } from 'lucide-react';
import { motion, useReducedMotion } from 'motion/react';
import {
    MorphingDialog,
    MorphingDialogTrigger,
    MorphingDialogContainer,
    MorphingDialogContent,
} from '@/components/ui/morphing-dialog';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { buttonVariants } from '@/components/ui/button';
import { cn } from '@/lib/utils';
import { useNavStore, type NavItem } from '@/components/modules/navbar';
import { CreateDialogContent as ChannelCreateContent } from '@/components/modules/channel/Create';
import { CreateDialogContent as GroupCreateContent } from '@/components/modules/group/Create';
import { CreateDialogContent as ModelCreateContent } from '@/components/modules/model/Create';
import { HomeHeaderActions } from '@/components/modules/home/HomeHeaderActions';
import { useTranslations } from 'use-intl';
import { useSearchStore } from './search-store';
import {
    useToolbarViewOptionsStore,
    TOOLBAR_PAGES,
    type ToolbarPage,
    type ChannelFilter,
    type GroupFilter,
    type ModelFilter,
    type ToolbarSortField,
    type ToolbarSortOrder,
} from './view-options-store';
import { DURATION, SPRING } from '@/lib/animations/fluid-transitions';

const CHANNEL_FILTER_OPTIONS: ChannelFilter[] = ['all', 'enabled', 'disabled'];
const GROUP_FILTER_OPTIONS: GroupFilter[] = ['all', 'with-members', 'empty'];
const MODEL_FILTER_OPTIONS: ModelFilter[] = ['all', 'priced', 'free', 'auto', 'manual', 'missing', 'scheduled'];
type CombinedSortOption = {
    value: `${ToolbarSortField}-${ToolbarSortOrder}`;
    field: ToolbarSortField;
    order: ToolbarSortOrder;
    labelKey: string;
};
const COMBINED_SORT_OPTIONS: readonly CombinedSortOption[] = [
    { value: 'name-asc', field: 'name', order: 'asc', labelKey: 'popover.nameAsc' },
    { value: 'name-desc', field: 'name', order: 'desc', labelKey: 'popover.nameDesc' },
    { value: 'created-asc', field: 'created', order: 'asc', labelKey: 'popover.createdAsc' },
    { value: 'created-desc', field: 'created', order: 'desc', labelKey: 'popover.createdDesc' },
] as const;

function isToolbarPage(item: NavItem): item is ToolbarPage {
    return (TOOLBAR_PAGES as readonly NavItem[]).includes(item);
}

function CreateDialogContent({ activeItem }: { activeItem: ToolbarPage }) {
    switch (activeItem) {
        case 'channel':
            return <ChannelCreateContent />;
        case 'group':
            return <GroupCreateContent />;
        case 'model':
            return <ModelCreateContent />;
    }
}

export function Toolbar() {
    const t = useTranslations('toolbar');
    const { activeItem } = useNavStore();
    const toolbarItem = isToolbarPage(activeItem) ? activeItem : null;
    const searchTerm = useSearchStore((s) => (toolbarItem ? s.searchTerms[toolbarItem] || '' : ''));
    const setSearchTerm = useSearchStore((s) => s.setSearchTerm);
    const layout = useToolbarViewOptionsStore((s) => (toolbarItem ? s.getLayout(toolbarItem) : 'grid'));
    const sortField = useToolbarViewOptionsStore((s) =>
        toolbarItem === 'channel' || toolbarItem === 'group' ? s.getSortField(toolbarItem) : 'name'
    );
    const sortOrder = useToolbarViewOptionsStore((s) => (toolbarItem ? s.getSortOrder(toolbarItem) : 'asc'));
    const setLayout = useToolbarViewOptionsStore((s) => s.setLayout);
    const setSortConfig = useToolbarViewOptionsStore((s) => s.setSortConfig);
    const setSortOrder = useToolbarViewOptionsStore((s) => s.setSortOrder);
    const channelFilter = useToolbarViewOptionsStore((s) => s.channelFilter);
    const groupFilter = useToolbarViewOptionsStore((s) => s.groupFilter);
    const modelFilter = useToolbarViewOptionsStore((s) => s.modelFilter);
    const setChannelFilter = useToolbarViewOptionsStore((s) => s.setChannelFilter);
    const setGroupFilter = useToolbarViewOptionsStore((s) => s.setGroupFilter);
    const setModelFilter = useToolbarViewOptionsStore((s) => s.setModelFilter);
    const expandedPage = useSearchStore((s) => s.expandedPage);
    const setExpandedPage = useSearchStore((s) => s.setExpandedPage);
    const shouldReduceMotion = useReducedMotion() ?? false;
    const searchExpanded = expandedPage === toolbarItem;

    if (activeItem === 'home') return <HomeHeaderActions />;
    if (!toolbarItem) return null;
    const showLayoutOptions = toolbarItem !== 'group';
    const showCombinedSortOptions = toolbarItem === 'channel' || toolbarItem === 'group';

    const channelFilterLabelKeys: Record<ChannelFilter, string> = {
        all: 'popover.filter.channel.all',
        enabled: 'popover.filter.channel.enabled',
        disabled: 'popover.filter.channel.disabled',
    };
    const groupFilterLabelKeys: Record<GroupFilter, string> = {
        all: 'popover.filter.group.all', 'with-members': 'popover.filter.group.withMembers',
        empty: 'popover.filter.group.empty',
    };
    const modelFilterLabelKeys: Record<ModelFilter, string> = {
        all: 'popover.filter.model.all',
        priced: 'popover.filter.model.priced',
        free: 'popover.filter.model.free',
        auto: 'popover.filter.model.auto',
        manual: 'popover.filter.model.manual',
        missing: 'popover.filter.model.missing',
        scheduled: 'popover.filter.model.scheduled',
    };

    const filterOptions = toolbarItem === 'channel'
        ? CHANNEL_FILTER_OPTIONS.map((value) => ({
            value,
            label: t(channelFilterLabelKeys[value]),
        }))
        : toolbarItem === 'group'
            ? GROUP_FILTER_OPTIONS.map((value) => ({
                value,
                label: t(groupFilterLabelKeys[value]),
            }))
            : MODEL_FILTER_OPTIONS.map((value) => ({
                value,
                label: t(modelFilterLabelKeys[value]),
            }));

    const activeFilter = toolbarItem === 'channel'
        ? channelFilter
        : toolbarItem === 'group'
            ? groupFilter
            : modelFilter;

    const handleFilterChange = (value: string) => {
        switch (toolbarItem) {
            case 'channel':
                setChannelFilter(value as ChannelFilter);
                break;
            case 'group':
                setGroupFilter(value as GroupFilter);
                break;
            case 'model':
                setModelFilter(value as ModelFilter);
                break;
        }
    };

    return (
        <motion.div
            initial={shouldReduceMotion ? { opacity: 0 } : { opacity: 0, scale: 0.94 }}
            animate={shouldReduceMotion ? { opacity: 1 } : { opacity: 1, scale: 1 }}
            transition={{ duration: DURATION.panel }}
            className={cn('flex items-center gap-2', searchExpanded && 'w-full sm:w-auto')}
        >
                {/* 搜索按钮/展开框 */}
                <div className={cn('relative h-9', searchExpanded ? 'min-w-0 flex-1 sm:w-9 sm:flex-none' : 'w-9 shrink-0')}>
                    {!searchExpanded ? (
                        <motion.button
                            layoutId={shouldReduceMotion ? undefined : "search-box"}
                            type="button"
                            aria-label={t('search')}
                            onClick={() => setExpandedPage(toolbarItem)}
                            className={buttonVariants({ variant: "ghost", size: "icon", className: "absolute inset-0 rounded-xl transition-none hover:bg-transparent text-muted-foreground hover:text-foreground" })}
                        >
                            <motion.span layout={shouldReduceMotion ? false : "position"}><Search className="size-4 transition-colors duration-300 motion-reduce:transition-none" aria-hidden="true" /></motion.span>
                        </motion.button>
                    ) : (
                        <motion.div
                            layoutId={shouldReduceMotion ? undefined : "search-box"}
                            className="flex h-9 w-full items-center gap-1.5 rounded-xl border border-border bg-card px-3 shadow-sm focus-within:border-ring focus-within:ring-ring/50 focus-within:ring-[3px] sm:absolute sm:right-0 sm:top-0 sm:z-10 sm:w-auto"
                            transition={shouldReduceMotion ? { duration: 0.12 } : SPRING.morph}
                        >
                            <motion.span layout={shouldReduceMotion ? false : "position"}><Search className="size-4 text-muted-foreground shrink-0" aria-hidden="true" /></motion.span>
                            <input
                                type="search"
                                value={searchTerm}
                                onChange={(e) => setSearchTerm(toolbarItem, e.target.value)}
                                aria-label={t('search')}
                                placeholder={t('searchPlaceholder')}
                                onKeyDown={(event) => {
                                    if (event.key !== 'Escape') return;
                                    event.preventDefault();
                                    setSearchTerm(toolbarItem, '');
                                    setExpandedPage(null);
                                }}
                                autoFocus
                                className="min-w-0 flex-1 bg-transparent text-base outline-hidden placeholder:text-muted-foreground sm:w-48 sm:flex-none sm:text-sm"
                            />
                            <motion.button
                                type="button"
                                initial={shouldReduceMotion ? false : { opacity: 0, scale: 0.85 }}
                                animate={{ opacity: 1, scale: 1 }}
                                transition={{ duration: 0.14 }}
                                aria-label={t('closeSearch')}
                                onClick={() => {
                                    setSearchTerm(toolbarItem, '');
                                    setExpandedPage(null);
                                }}
                                className="focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring -mr-1 inline-flex size-7 items-center justify-center rounded-lg shrink-0 text-muted-foreground hover:bg-muted hover:text-foreground transition-colors motion-reduce:transition-none"
                            >
                                <X className="size-3.5" aria-hidden="true" />
                            </motion.button>
                        </motion.div>
                    )}
                </div>

                <Popover>
                    <PopoverTrigger asChild>
                        <button
                            type="button"
                            aria-label={t('popover.ariaLabel')}
                            className={buttonVariants({
                                variant: 'ghost',
                                size: 'icon',
                                className: 'rounded-xl transition-none hover:bg-transparent text-muted-foreground hover:text-foreground',
                            })}
                        >
                            <SlidersHorizontal className="size-4 transition-colors duration-300 motion-reduce:transition-none" aria-hidden="true" />
                        </button>
                    </PopoverTrigger>
                    <PopoverContent
                        align="center"
                        side="bottom"
                        sideOffset={8}
                        className="w-64 p-3 shadow-xl"
                    >
                        <div className="grid gap-3">
                            {showLayoutOptions && (
                                <div className="grid gap-2">
                                    <p className="text-xs font-medium text-muted-foreground">{t('popover.layout')}</p>
                                    <div className="grid grid-cols-2 gap-2">
                                        <button
                                            type="button"
                                            aria-pressed={layout === 'grid'}
                                            onClick={() => setLayout(toolbarItem, 'grid')}
                                            className={cn("focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring", 'h-9 sm:h-8 rounded-lg border text-xs font-medium inline-flex items-center justify-center gap-1.5 transition-colors motion-reduce:transition-none',
                                                layout === 'grid'
                                                    ? 'border-primary/30 bg-primary text-primary-foreground'
                                                    : 'border-border bg-muted/50 text-foreground hover:bg-muted'
                                            )}
                                        >
                                            <LayoutGrid className="size-3.5" aria-hidden="true" />
                                            {t('popover.grid')}
                                        </button>
                                        <button
                                            type="button"
                                            aria-pressed={layout === 'list'}
                                            onClick={() => setLayout(toolbarItem, 'list')}
                                            className={cn("focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring", 'h-9 sm:h-8 rounded-lg border text-xs font-medium inline-flex items-center justify-center gap-1.5 transition-colors motion-reduce:transition-none',
                                                layout === 'list'
                                                    ? 'border-primary/30 bg-primary text-primary-foreground'
                                                    : 'border-border bg-muted/50 text-foreground hover:bg-muted'
                                            )}
                                        >
                                            <List className="size-3.5" aria-hidden="true" />
                                            {t('popover.list')}
                                        </button>
                                    </div>
                                </div>
                            )}

                            <div className="grid gap-2">
                                <p className="text-xs font-medium text-muted-foreground">{t('popover.sort')}</p>
                                {showCombinedSortOptions ? (
                                    <div className="grid grid-cols-2 gap-2">
                                        {COMBINED_SORT_OPTIONS.map((option) => (
                                            <button
                                                key={option.value}
                                                type="button"
                                                aria-pressed={sortField === option.field && sortOrder === option.order}
                                                onClick={() => {
                                                    if (toolbarItem === 'channel' || toolbarItem === 'group') {
                                                        setSortConfig(toolbarItem, option.field, option.order);
                                                    }
                                                }}
                                                className={cn("focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring", 'h-9 sm:h-8 rounded-lg border text-xs font-medium inline-flex items-center justify-center gap-1.5 transition-colors motion-reduce:transition-none',
                                                    sortField === option.field && sortOrder === option.order
                                                        ? 'border-primary/30 bg-primary text-primary-foreground'
                                                        : 'border-border bg-muted/50 text-foreground hover:bg-muted'
                                                )}
                                            >
                                                {option.field === 'name'
                                                    ? (option.order === 'asc'
                                                        ? <ArrowUpAZ className="size-3.5" aria-hidden="true" />
                                                        : <ArrowDownZA className="size-3.5" aria-hidden="true" />)
                                                    : <Clock3 className="size-3.5" aria-hidden="true" />}
                                                {t(option.labelKey)}
                                            </button>
                                        ))}
                                    </div>
                                ) : (
                                    <div className="grid grid-cols-2 gap-2">
                                        <button
                                            type="button"
                                            aria-pressed={sortOrder === 'asc'}
                                            onClick={() => setSortOrder(toolbarItem, 'asc')}
                                            className={cn("focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring", 'h-9 sm:h-8 rounded-lg border text-xs font-medium inline-flex items-center justify-center gap-1.5 transition-colors motion-reduce:transition-none',
                                                sortOrder === 'asc'
                                                    ? 'border-primary/30 bg-primary text-primary-foreground'
                                                    : 'border-border bg-muted/50 text-foreground hover:bg-muted'
                                            )}
                                        >
                                            <ArrowUpAZ className="size-3.5" aria-hidden="true" />
                                            {t('popover.nameAsc')}
                                        </button>
                                        <button
                                            type="button"
                                            aria-pressed={sortOrder === 'desc'}
                                            onClick={() => setSortOrder(toolbarItem, 'desc')}
                                            className={cn("focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring", 'h-9 sm:h-8 rounded-lg border text-xs font-medium inline-flex items-center justify-center gap-1.5 transition-colors motion-reduce:transition-none',
                                                sortOrder === 'desc'
                                                    ? 'border-primary/30 bg-primary text-primary-foreground'
                                                    : 'border-border bg-muted/50 text-foreground hover:bg-muted'
                                            )}
                                        >
                                            <ArrowDownZA className="size-3.5" aria-hidden="true" />
                                            {t('popover.nameDesc')}
                                        </button>
                                    </div>
                                )}
                            </div>

                            <div className="grid gap-2">
                                <p className="text-xs font-medium text-muted-foreground">{t('popover.filter.title')}</p>
                                <div className="grid gap-2">
                                    {filterOptions.map((option) => (
                                        <button
                                            key={option.value}
                                            type="button"
                                            aria-pressed={activeFilter === option.value}
                                            onClick={() => handleFilterChange(option.value)}
                                            className={cn("focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring", 'h-9 sm:h-8 rounded-lg border px-2 text-xs font-medium text-left transition-colors motion-reduce:transition-none',
                                                activeFilter === option.value
                                                    ? 'border-primary/30 bg-primary text-primary-foreground'
                                                    : 'border-border bg-muted/50 text-foreground hover:bg-muted'
                                            )}
                                        >
                                            {option.label}
                                        </button>
                                    ))}
                                </div>
                            </div>
                        </div>
                    </PopoverContent>
                </Popover>

                {/* 创建按钮 */}
                <MorphingDialog>
                    <MorphingDialogTrigger className={buttonVariants({ variant: "ghost", size: "icon", className: "rounded-xl transition-none hover:bg-transparent text-muted-foreground hover:text-foreground" })}>
                        <Plus className="size-4 transition-colors duration-300 motion-reduce:transition-none" aria-hidden="true" />
                        <span className="sr-only">{t('create')}</span>
                    </MorphingDialogTrigger>

                    <MorphingDialogContainer>
                        <MorphingDialogContent
                            dismissOnClickOutside={false}
                            className={cn( 'flex min-h-0 min-w-0 w-(--overlay-width) max-w-full flex-col overflow-hidden rounded-3xl bg-card px-4 py-5 text-card-foreground sm:px-6',
                                toolbarItem === 'group'
                                    ? 'h-full max-h-full md:max-w-[944px]'
                                    : 'max-h-(--overlay-height) md:max-w-[624px]'
                            )}
                        >
                            <CreateDialogContent activeItem={toolbarItem} />
                        </MorphingDialogContent>
                    </MorphingDialogContainer>
                </MorphingDialog>
        </motion.div>
    );
}

export { useSearchStore } from './search-store';
export { useToolbarViewOptionsStore } from './view-options-store';
