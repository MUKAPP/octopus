import { useCallback, useEffect, useId, useMemo, useRef, useState, type FormEvent } from 'react';
import { AnimatePresence, motion, useReducedMotion } from 'motion/react';
import { Check, ChevronDownIcon, Plus, Search, SearchX, Sparkles, Trash2 } from 'lucide-react';
import { useTranslations } from 'use-intl';
import * as AccordionPrimitive from '@radix-ui/react-accordion';
import { useModelChannelList, type LLMChannel } from '@/api/model';
import { Button } from '@/components/ui/button';
import { Field, FieldGroup, FieldLabel } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { Accordion, AccordionContent, AccordionItem } from '@/components/ui/accordion';
import {
    AlertDialog,
    AlertDialogAction,
    AlertDialogCancel,
    AlertDialogContent,
    AlertDialogDescription,
    AlertDialogFooter,
    AlertDialogHeader,
    AlertDialogTitle,
    AlertDialogTrigger,
} from '@/components/ui/alert-dialog';
import { cn } from '@/lib/utils';
import { getModelIcon } from '@/lib/model-icons';
import { GroupMode } from '@/api/group';
import type { SelectedMember } from './ItemList';
import { MemberList } from './ItemList';
import { matchesGroupName, memberKey, normalizeKey, MODE_LABELS } from './utils';
import { DURATION, EASING, SPRING } from '@/lib/animations/fluid-transitions';
import { Tabs, TabsList, TabsTrigger, TabsContents, TabsContent } from '@/components/animate-ui/components/animate/tabs';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/animate-ui/components/animate/tooltip';
import { HelpCircle } from 'lucide-react';
import { ExtensionSlot } from '@/extensions';
import { ProgressiveBlurCard } from '@/components/common/ProgressiveBlurCard';
import { MorphingDialogClose, MorphingDialogDescription, MorphingDialogTitle } from '@/components/ui/morphing-dialog';



export type GroupEditorValues = {
    name: string;
    match_regex: string;
    mode: GroupMode;
    first_token_time_out: number;
    session_keep_time: number;
    members: SelectedMember[];
};

function ModelPickerSection({
    modelChannels,
    selectedMembers,
    onAdd,
    onAutoAdd,
    autoAddDisabled,
}: {
    modelChannels: LLMChannel[];
    selectedMembers: SelectedMember[];
    onAdd: (channel: LLMChannel) => void;
    onAutoAdd: () => void;
    autoAddDisabled: boolean;
}) {
    const t = useTranslations('group');
    const [searchKeyword, setSearchKeyword] = useState('');

    const selectedKeys = useMemo(() => new Set(selectedMembers.map(memberKey)), [selectedMembers]);
    const normalizedSearch = searchKeyword.trim().toLowerCase();

    const channels = useMemo(() => {
        const byId = new Map<number, { id: number; name: string; models: LLMChannel[] }>();
        modelChannels.forEach((mc) => {
            const existing = byId.get(mc.channel_id);
            if (existing) existing.models.push(mc);
            else byId.set(mc.channel_id, { id: mc.channel_id, name: mc.channel_name, models: [mc] });
        });

        return Array.from(byId.values())
            .map((c) => ({ ...c, models: [...c.models].sort((a, b) => a.name.localeCompare(b.name)) }))
            .sort((a, b) => a.id - b.id);
    }, [modelChannels]);

    const filteredChannels = useMemo(() => {
        if (!normalizedSearch) return channels;
        return channels.reduce<typeof channels>((acc, channel) => {
            if (channel.name.toLowerCase().includes(normalizedSearch)) {
                acc.push(channel);
                return acc;
            }

            const models = channel.models.filter((model) => model.name.toLowerCase().includes(normalizedSearch));
            if (models.length > 0) acc.push({ ...channel, models });
            return acc;
        }, []);
    }, [channels, normalizedSearch]);

    return (
        <div className="flex h-full min-h-0 min-w-0 flex-col overflow-hidden rounded-xl border border-border/50 bg-muted/30">
            <div className="flex min-w-0 items-center gap-2 border-b border-border/30 bg-muted/50 px-3 py-2 md:grid md:grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)]">
                <span className="hidden min-w-0 justify-self-start text-sm font-medium text-foreground md:inline">
                    {t('form.addItem')}
                </span>

                <div className="relative min-w-0 flex-1 md:w-30 md:flex-none md:justify-self-center">
                    <Search className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground md:left-2" />
                    <Input
                        value={searchKeyword}
                        onChange={(event) => setSearchKeyword(event.target.value)}
                        placeholder={t('form.search')}
                        className="h-8 rounded-lg border-input bg-background/70 pl-8 pr-2 text-base placeholder:text-xs shadow-none md:h-7 md:pl-7 md:text-xs"
                        aria-label={t('form.search')}
                    />
                </div>

                <button
                    type="button"
                    onClick={onAutoAdd}
                    className={cn("pressable focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring", 'shrink-0 flex items-center gap-1 px-2 py-1 rounded-lg text-xs font-medium md:justify-self-end',
                        autoAddDisabled
                            ? 'text-muted-foreground/50 cursor-not-allowed'
                            : 'hover:bg-muted text-muted-foreground hover:text-foreground'
                    )}
                    disabled={autoAddDisabled}
                    title={t('form.autoAdd')}
                >
                    <Sparkles className="size-3.5" />
                    <span>{t('form.autoAdd')}</span>
                </button>
            </div>

            <div className="scrollbar flex-1 min-h-0 min-w-0 overflow-y-auto p-2">
                {filteredChannels.length === 0 ? (
                    <div className="flex h-full min-h-32 flex-col items-center justify-center gap-2 text-center text-muted-foreground">
                        <SearchX className="size-8 opacity-40" aria-hidden="true" />
                        <p className="text-xs">{t('form.noMatchingModels')}</p>
                    </div>
                ) : (
                <Accordion type="multiple" className="w-full space-y-2">
                    {filteredChannels.map((channel) => {
                        const total = channel.models.length;
                        const selectedCount = channel.models.reduce(
                            (acc, m) => acc + (selectedKeys.has(memberKey(m)) ? 1 : 0),
                            0
                        );
                        const available = total - selectedCount;

                        return (
                            <AccordionItem key={channel.id} value={`channel-${channel.id}`}>
                                <AccordionPrimitive.Header className="rounded-lg bg-muted sticky top-0 z-10 flex px-2 overflow-hidden">
                                    <AccordionPrimitive.Trigger className="flex flex-1 min-w-0 items-center gap-3 py-3 text-left text-sm transition-[color,box-shadow] motion-reduce:transition-none outline-none focus-visible:ring-[3px] disabled:pointer-events-none disabled:opacity-50 md:gap-4 md:py-4 [&[data-state=open]>svg]:rotate-180">
                                        <span className="truncate">{channel.name}</span>
                                        <span className="text-xs text-muted-foreground shrink-0">
                                            {available}/{total}
                                        </span>
                                        <ChevronDownIcon className="text-muted-foreground pointer-events-none size-4 shrink-0 transition-transform duration-200 motion-reduce:transition-none" />
                                    </AccordionPrimitive.Trigger>
                                </AccordionPrimitive.Header>
                                <AccordionContent className="px-2 pt-2">
                                    <div className="flex flex-col gap-1.5">
                                        {channel.models.map((m) => {
                                            const isSelected = selectedKeys.has(memberKey(m));
                                            const { Icon: ModelIcon, className: iconClassName } = getModelIcon(m.name);
                                            return (
                                                <button
                                                    key={memberKey(m)}
                                                    type="button"
                                                    onClick={() => !isSelected && onAdd(m)}
                                                    disabled={isSelected}
                                                    className={cn("action-row focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring", 'w-full flex items-center justify-between gap-2 rounded-lg border border-border/50 bg-background px-2.5 py-2 text-left',
                                                        isSelected ? 'opacity-60 cursor-not-allowed' : 'hover:bg-muted'
                                                    )}
                                                >
                                                    <span className="flex items-center gap-2 min-w-0">
                                                        <ModelIcon aria-hidden="true" className={iconClassName} width={16} height={16} />
                                                        <span className="text-sm font-medium truncate">{m.name}</span>
                                                    </span>

                                                    <span className="shrink-0 text-muted-foreground">
                                                        {isSelected ? (
                                                            <Check className="size-4 text-primary" />
                                                        ) : (
                                                            <Plus className="size-4" />
                                                        )}
                                                    </span>
                                                </button>
                                            );
                                        })}
                                    </div>
                                </AccordionContent>
                            </AccordionItem>
                        );
                    })}
                </Accordion>
                )}
            </div>
        </div>
    );
}

function SortSection({
    members,
    onReorder,
    onRemove,
    onWeightChange,
    removingIds,
    showWeight,
    showRate,
    onClear,
}: {
    members: SelectedMember[];
    onReorder: (members: SelectedMember[]) => void;
    onRemove: (id: string) => void;
    onWeightChange: (id: string, weight: number) => void;
    removingIds: Set<string>;
    showWeight: boolean;
    showRate: boolean;
    onClear: () => void;
}) {
    const t = useTranslations('group');

    return (
        <div className="flex h-full min-h-0 min-w-0 flex-col overflow-hidden rounded-xl border border-border/50 bg-muted/30">
            <div className="flex items-center justify-between px-3 py-2 border-b border-border/30 bg-muted/50">
                <span className="text-sm font-medium text-foreground">
                    {t('form.items')}
                    {members.length > 0 && (
                        <span className="ml-1.5 text-xs text-muted-foreground font-normal">
                            ({members.length})
                        </span>
                    )}
                </span>
                <AlertDialog>
                    <AlertDialogTrigger asChild>
                        <button
                            type="button"
                            disabled={members.length === 0}
                            className={cn("pressable focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring", 'flex items-center gap-1 px-2 py-1 rounded-lg text-xs font-medium',
                                members.length === 0
                                    ? 'text-muted-foreground/50 cursor-not-allowed'
                                    : 'hover:bg-muted text-muted-foreground hover:text-foreground'
                            )}
                            title={t('form.clear')}
                        >
                            <Trash2 className="size-3.5" />
                            <span>{t('form.clear')}</span>
                        </button>
                    </AlertDialogTrigger>
                    <AlertDialogContent>
                        <AlertDialogHeader>
                            <AlertDialogTitle>{t('form.clearConfirm.title')}</AlertDialogTitle>
                            <AlertDialogDescription>{t('form.clearConfirm.description')}</AlertDialogDescription>
                        </AlertDialogHeader>
                        <AlertDialogFooter>
                            <AlertDialogCancel>{t('detail.actions.cancel')}</AlertDialogCancel>
                            <AlertDialogAction variant="destructive" onClick={onClear}>
                                {t('form.clearConfirm.confirm')}
                            </AlertDialogAction>
                        </AlertDialogFooter>
                    </AlertDialogContent>
                </AlertDialog>
            </div>

            <div className="flex-1 min-h-0 min-w-0">
                <MemberList
                    members={members}
                    onReorder={onReorder}
                    onRemove={onRemove}
                    onWeightChange={onWeightChange}
                    removingIds={removingIds}
                    showWeight={showWeight}
                    showRate={showRate}
                    showReorderActions
                    showConfirmDelete={false}
                />
            </div>
        </div>
    );
}

export function GroupEditor({
    title,
    initial,
    submitText,
    submittingText,
    isSubmitting,
    onSubmit,
    onCancel,
}: {
    title: string;
    initial?: Partial<GroupEditorValues>;
    submitText: string;
    submittingText: string;
    isSubmitting: boolean;
    onSubmit: (values: GroupEditorValues) => void;
    onCancel?: () => void;
}) {
    const t = useTranslations('group');
    const { data: modelChannels = [] } = useModelChannelList();

    const [groupName, setGroupName] = useState(initial?.name ?? '');
    const [matchRegex, setMatchRegex] = useState(initial?.match_regex ?? '');
    const [mode, setMode] = useState<GroupMode>((initial?.mode ?? 1) as GroupMode);
    const [firstTokenTimeOut, setFirstTokenTimeOut] = useState<number>(initial?.first_token_time_out ?? 0);
    const [firstTokenTimeOutDraft, setFirstTokenTimeOutDraft] = useState<string | null>(null);
    const [sessionKeepTime, setSessionKeepTime] = useState<number>(initial?.session_keep_time ?? 0);
    const [sessionKeepTimeDraft, setSessionKeepTimeDraft] = useState<string | null>(null);
    const [selectedMembers, setSelectedMembers] = useState<SelectedMember[]>(initial?.members ?? []);
    const [removingIds, setRemovingIds] = useState<Set<string>>(new Set());
    const [mobileTab, setMobileTab] = useState<string>(() => (initial?.members?.length ?? 0) > 0 ? 'selected' : 'picker');
    const [mobileAdvancedOpen, setMobileAdvancedOpen] = useState(false);
    const [isMobile, setIsMobile] = useState(() =>
        typeof window !== 'undefined' ? window.matchMedia('(max-width: 767px)').matches : false
    );
    const editorId = useId();
    const shouldReduceMotion = useReducedMotion() ?? false;
    const removeTimersRef = useRef<Set<ReturnType<typeof setTimeout>>>(new Set());

    useEffect(() => {
        const mql = window.matchMedia('(max-width: 767px)');
        const onChange = (event: MediaQueryListEvent) => setIsMobile(event.matches);
        mql.addEventListener('change', onChange);
        return () => mql.removeEventListener('change', onChange);
    }, []);

    useEffect(() => {
        const timers = removeTimersRef.current;
        return () => {
            timers.forEach((timer) => clearTimeout(timer));
            timers.clear();
        };
    }, []);

    const groupKey = normalizeKey(groupName);
    const regexKey = matchRegex.trim();

    const { matchedModelChannels, regexError } = useMemo(() => {
        const parseRegex = (input: string): RegExp => {
            const inlineMatch = input.match(/^\(\?([ism]+)\)(.+)$/);
            if (inlineMatch) {
                const flagMap: Record<string, string> = { i: 'i', s: 's', m: 'm' };
                const flags = inlineMatch[1].split('').map(f => flagMap[f] || '').join('');
                return new RegExp(inlineMatch[2], flags);
            }

            return new RegExp(input);
        };

        if (regexKey) {
            try {
                const re = parseRegex(regexKey);
                return { matchedModelChannels: modelChannels.filter((mc) => re.test(mc.name)), regexError: '' };
            } catch (e) {
                return { matchedModelChannels: [], regexError: (e as Error)?.message ?? 'Invalid regex' };
            }
        }
        if (!groupKey) return { matchedModelChannels: [], regexError: '' };
        return { matchedModelChannels: modelChannels.filter((mc) => matchesGroupName(mc.name, groupKey)), regexError: '' };
    }, [groupKey, regexKey, modelChannels]);

    const handleAddMember = useCallback((channel: LLMChannel) => {
        const key = memberKey(channel);
        setSelectedMembers((prev) => {
            if (prev.some((m) => m.id === key)) return prev;
            return [...prev, { ...channel, id: key, weight: 1 }];
        });
    }, []);

    const autoAddDisabled = useMemo(() => {
        if ((!regexKey && !groupKey) || regexError || matchedModelChannels.length === 0) return true;
        const existing = new Set(selectedMembers.map((m) => m.id));
        return matchedModelChannels.every((mc) => existing.has(memberKey(mc)));
    }, [groupKey, regexKey, regexError, matchedModelChannels, selectedMembers]);

    const handleAutoAdd = useCallback(() => {
        if (matchedModelChannels.length === 0) return;
        setSelectedMembers((prev) => {
            const existing = new Set(prev.map((m) => m.id));
            const toAdd = matchedModelChannels
                .filter((mc) => !existing.has(memberKey(mc)))
                .map((mc) => ({ ...mc, id: memberKey(mc), weight: 1 }));
            return toAdd.length ? [...prev, ...toAdd] : prev;
        });
    }, [matchedModelChannels]);

    const handleWeightChange = useCallback((id: string, weight: number) => {
        setSelectedMembers((prev) => prev.map((m) => m.id === id ? { ...m, weight } : m));
    }, []);

    const handleRemoveMember = useCallback((id: string) => {
        setRemovingIds((prev) => new Set(prev).add(id));
        const timer = setTimeout(() => {
            removeTimersRef.current.delete(timer);
            setSelectedMembers((prev) => prev.filter((m) => m.id !== id));
            setRemovingIds((prev) => { const n = new Set(prev); n.delete(id); return n; });
        }, 200);
        removeTimersRef.current.add(timer);
    }, []);

    const handleClearMembers = useCallback(() => {
        removeTimersRef.current.forEach((timer) => clearTimeout(timer));
        removeTimersRef.current.clear();
        setSelectedMembers([]);
        setRemovingIds(new Set());
    }, []);

    const isValid = groupKey.length > 0 && selectedMembers.length > 0 && !regexError;
    const showMobileAdvanced = mobileAdvancedOpen || Boolean(regexError);
    const mobileAdvancedBadgeCount = (regexKey ? 1 : 0) + (firstTokenTimeOut > 0 ? 1 : 0) + (sessionKeepTime > 0 ? 1 : 0);

    const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
        event.preventDefault();
        if (!isValid) return;
        onSubmit({
            name: groupName,
            match_regex: regexKey,
            mode,
            first_token_time_out: firstTokenTimeOut,
            session_keep_time: sessionKeepTime,
            members: selectedMembers,
        });
    };


    const advancedFields = (
        <>
            <Field className="col-span-2 md:col-span-1">
                <FieldLabel htmlFor="group-match-regex">{t('form.matchRegex')}</FieldLabel>
                <Input
                    id="group-match-regex"
                    value={matchRegex}
                    onChange={(e) => setMatchRegex(e.target.value)}
                    className="rounded-xl"
                    placeholder={t('form.matchRegexPlaceholder')}
                />
                {regexError && (
                    <p className="mt-1 text-xs text-destructive">
                        {t('form.matchRegexInvalid')}
                        <span className="mt-0.5 block break-all font-mono text-[11px] opacity-80">{regexError}</span>
                    </p>
                )}
            </Field>

            <Field>
                <FieldLabel htmlFor="group-first-token-time-out">
                    {t('form.firstTokenTimeOut')}
                    <Tooltip>
                        <TooltipTrigger asChild>
                            <button
                                type="button"
                                aria-label={t('form.firstTokenTimeOutHint')}
                                className="pressable inline-flex rounded-full text-muted-foreground hover:text-foreground focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
                            >
                                <HelpCircle className="size-4" />
                            </button>
                        </TooltipTrigger>
                        <TooltipContent>
                            {t('form.firstTokenTimeOutHint')}
                        </TooltipContent>
                    </Tooltip>
                </FieldLabel>
                <Input
                    id="group-first-token-time-out"
                    type="text"
                    inputMode="numeric"
                    autoComplete="off"
                    value={firstTokenTimeOutDraft ?? String(firstTokenTimeOut)}
                    onFocus={() => setFirstTokenTimeOutDraft(String(firstTokenTimeOut))}
                    onChange={(e) => {
                        const raw = e.target.value;
                        if (!/^\d*$/.test(raw)) return;
                        setFirstTokenTimeOutDraft(raw);
                        if (raw === '') return;
                        const n = Number.parseInt(raw, 10);
                        if (Number.isFinite(n) && n >= 0) setFirstTokenTimeOut(n);
                    }}
                    onBlur={() => {
                        const parsed = Number.parseInt(firstTokenTimeOutDraft ?? '', 10);
                        setFirstTokenTimeOut(Number.isFinite(parsed) && parsed > 0 ? parsed : 0);
                        setFirstTokenTimeOutDraft(null);
                    }}
                    className="rounded-xl"
                />
            </Field>

            <Field>
                <FieldLabel htmlFor="group-session-keep-time">
                    {t('form.sessionKeepTime')}
                    <Tooltip>
                        <TooltipTrigger asChild>
                            <button
                                type="button"
                                aria-label={t('form.sessionKeepTimeHint')}
                                className="pressable inline-flex rounded-full text-muted-foreground hover:text-foreground focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
                            >
                                <HelpCircle className="size-4" />
                            </button>
                        </TooltipTrigger>
                        <TooltipContent>
                            {t('form.sessionKeepTimeHint')}
                        </TooltipContent>
                    </Tooltip>
                </FieldLabel>
                <Input
                    id="group-session-keep-time"
                    type="text"
                    inputMode="numeric"
                    autoComplete="off"
                    value={sessionKeepTimeDraft ?? String(sessionKeepTime)}
                    onFocus={() => setSessionKeepTimeDraft(String(sessionKeepTime))}
                    onChange={(e) => {
                        const raw = e.target.value;
                        if (!/^\d*$/.test(raw)) return;
                        setSessionKeepTimeDraft(raw);
                        if (raw === '') return;
                        const n = Number.parseInt(raw, 10);
                        if (Number.isFinite(n) && n >= 0) setSessionKeepTime(n);
                    }}
                    onBlur={() => {
                        const parsed = Number.parseInt(sessionKeepTimeDraft ?? '', 10);
                        setSessionKeepTime(Number.isFinite(parsed) && parsed > 0 ? parsed : 0);
                        setSessionKeepTimeDraft(null);
                    }}
                    className="rounded-xl"
                />
            </Field>
        </>
    );

    const modelPicker = (
        <ModelPickerSection
            modelChannels={modelChannels}
            selectedMembers={selectedMembers}
            onAdd={handleAddMember}
            onAutoAdd={handleAutoAdd}
            autoAddDisabled={autoAddDisabled}
        />
    );
    const selectedModels = (
        <SortSection
            members={selectedMembers}
            onReorder={setSelectedMembers}
            onRemove={handleRemoveMember}
            onWeightChange={handleWeightChange}
            removingIds={removingIds}
            showWeight={mode === GroupMode.Weighted}
            showRate={mode === GroupMode.RatePriority}
            onClear={handleClearMembers}
        />
    );

    return (
        <form onSubmit={handleSubmit} className="flex h-full min-h-0 min-w-0 w-full flex-col">
            <div className="scrollbar -mx-4 -mt-5 flex min-h-0 min-w-0 flex-1 scroll-pt-19 flex-col overflow-y-auto overscroll-contain px-4 pb-3 sm:-mx-6 sm:px-6 md:pb-4">
                <MorphingDialogTitle className="sticky top-0 z-10 -mx-4 mb-4 flex shrink-0 items-center justify-between px-4 pt-5 sm:-mx-6 sm:px-6">
                    <ProgressiveBlurCard />
                    <h2 className="text-2xl font-bold text-card-foreground">{title}</h2>
                    <MorphingDialogClose
                        className="relative right-0 top-0"
                        variants={{
                            initial: { opacity: 0, scale: 0.8 },
                            animate: { opacity: 1, scale: 1 },
                            exit: { opacity: 0, scale: 0.8 },
                        }}
                    />
                </MorphingDialogTitle>
                <MorphingDialogDescription disableLayoutAnimation className="min-h-0 min-w-0 flex-1">
                    <FieldGroup className="flex h-full min-h-0 w-full min-w-0 flex-col gap-3 px-1 pt-1 md:gap-4">
                        <div className="grid shrink-0 min-w-0 grid-cols-1 md:grid-cols-2 md:gap-4 lg:grid-cols-4">
                            <Field>
                                <div className="flex items-center justify-between gap-2">
                                    <FieldLabel htmlFor="group-name">{t('form.name')}</FieldLabel>
                                    <button
                                        type="button"
                                        aria-expanded={showMobileAdvanced}
                                        onClick={() => setMobileAdvancedOpen((prev) => !prev)}
                                        className="pressable inline-flex items-center gap-1 rounded-lg px-2 py-0.5 text-xs font-medium text-muted-foreground hover:bg-muted hover:text-foreground focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring md:hidden"
                                    >
                                        <span>{t('form.advanced')}</span>
                                        {mobileAdvancedBadgeCount > 0 && !showMobileAdvanced && (
                                            <span className="inline-flex size-4 items-center justify-center rounded-full bg-primary/15 text-[10px] font-semibold tabular-nums text-primary">
                                                {mobileAdvancedBadgeCount}
                                            </span>
                                        )}
                                        <ChevronDownIcon
                                            className={cn(
                                                'size-3.5 transition-transform duration-200 motion-reduce:transition-none',
                                                showMobileAdvanced && 'rotate-180'
                                            )}
                                        />
                                    </button>
                                </div>
                                <Input
                                    id="group-name"
                                    value={groupName}
                                    onChange={(e) => setGroupName(e.target.value)}
                                    className="rounded-xl"
                                />
                            </Field>

                            {isMobile ? (
                                <AnimatePresence initial={false}>
                                    {showMobileAdvanced && (
                                        <motion.div
                                            key="mobile-advanced"
                                            initial={shouldReduceMotion ? { opacity: 0 } : { height: 0, opacity: 0 }}
                                            animate={shouldReduceMotion ? { opacity: 1 } : { height: 'auto', opacity: 1 }}
                                            exit={shouldReduceMotion ? { opacity: 0 } : { height: 0, opacity: 0 }}
                                            transition={shouldReduceMotion ? { duration: 0.12 } : { duration: DURATION.panel, ease: EASING.easeOutCubic }}
                                            className="overflow-hidden"
                                        >
                                            <div className="pt-3">
                                                <div className="grid grid-cols-2 gap-3 rounded-xl border border-border/50 bg-muted/25 p-3">
                                                    {advancedFields}
                                                </div>
                                            </div>
                                        </motion.div>
                                    )}
                                </AnimatePresence>
                            ) : (
                                advancedFields
                            )}
                        </div>

                        {/* Mode */}
                        <ExtensionSlot id="group.form" className="shrink-0" context={{
                            formData: { name: groupName, match_regex: matchRegex, mode, first_token_time_out: firstTokenTimeOut, session_keep_time: sessionKeepTime, members: selectedMembers },
                            onFormDataChange: (values: GroupEditorValues) => {
                                setGroupName(values.name);
                                setMatchRegex(values.match_regex);
                                setMode(values.mode);
                                setFirstTokenTimeOut(values.first_token_time_out);
                                setFirstTokenTimeOutDraft(null);
                                setSessionKeepTime(values.session_keep_time);
                                setSessionKeepTimeDraft(null);
                                setSelectedMembers(values.members);
                            },
                        }} />
                        <div className="isolate flex shrink-0 min-w-0 items-center gap-1">
                            {([1, 2, 3, 4, 5] as const).map((m) => (
                                <button
                                    key={m}
                                    type="button"
                                    aria-pressed={mode === m}
                                    onClick={() => setMode(m)}
                                    className={cn(
                                        'pressable relative flex-auto min-w-0 rounded-lg bg-muted px-1.5 py-1.5 text-center text-[11px] whitespace-nowrap hover:bg-primary/10 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring sm:text-xs md:py-1',
                                        mode === m && 'text-primary-foreground'
                                    )}
                                >
                                    {mode === m && (
                                        <motion.span
                                            layoutId={shouldReduceMotion ? undefined : `group-editor-mode-${editorId}`}
                                            layoutDependency={mode}
                                            transition={shouldReduceMotion ? { duration: 0.12 } : SPRING.morph}
                                            className="pointer-events-none absolute inset-0 z-1 rounded-lg bg-primary"
                                        />
                                    )}
                                    <span className="relative z-10 block truncate">{t(`mode.${MODE_LABELS[m]}`)}</span>
                                </button>
                            ))}
                        </div>

                        {isMobile ? (
                            <Tabs value={mobileTab} onValueChange={setMobileTab} className="min-h-0 min-w-0 flex-1 gap-3">
                                <TabsList className="grid h-auto w-full shrink-0 grid-cols-2">
                                    <TabsTrigger type="button" value="selected" className="text-xs">
                                        {t('form.items')}
                                        <span
                                            className={cn(
                                                'inline-flex min-w-5 items-center justify-center rounded-full px-1.5 text-[11px] tabular-nums transition-colors motion-reduce:transition-none',
                                                mobileTab === 'selected'
                                                    ? 'bg-primary/12 text-primary'
                                                    : 'bg-background/70 text-muted-foreground'
                                            )}
                                        >
                                            {selectedMembers.length}
                                        </span>
                                    </TabsTrigger>
                                    <TabsTrigger type="button" value="picker" className="text-xs">
                                        <Plus className="size-3.5" />
                                        {t('form.addItem')}
                                    </TabsTrigger>
                                </TabsList>
                                <TabsContents fill className="min-h-56 flex-1">
                                    <TabsContent value="selected" className="h-full">{selectedModels}</TabsContent>
                                    <TabsContent value="picker" className="h-full">{modelPicker}</TabsContent>
                                </TabsContents>
                            </Tabs>
                        ) : (
                            <div className="grid min-h-0 min-w-0 flex-1 grid-cols-2 grid-rows-1 gap-4">
                                {modelPicker}
                                {selectedModels}
                            </div>
                        )}
                    </FieldGroup>
                </MorphingDialogDescription>
            </div>

            <div className="shrink-0 border-t border-border/50 pt-4">
                <div className="flex gap-2">
                    {onCancel && (
                        <Button type="button" variant="secondary" className="flex-1 rounded-xl h-11" onClick={onCancel}>
                            {t('detail.actions.cancel')}
                        </Button>
                    )}
                    <Button
                        type="submit"
                        disabled={!isValid || isSubmitting}
                        className="flex-1 rounded-xl h-11"
                    >
                        {isSubmitting ? submittingText : submitText}
                    </Button>
                </div>
            </div>
        </form>
    );
}
