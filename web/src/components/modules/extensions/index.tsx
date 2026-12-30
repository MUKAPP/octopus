import { useEffect, useId, useRef, useState, useSyncExternalStore, type ReactNode } from 'react';
import { AnimatePresence, motion, useIsPresent, useReducedMotion } from 'motion/react';
import * as AccordionPrimitive from '@radix-ui/react-accordion';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslations } from 'use-intl';
import { cn } from '@/lib/utils';
import {
    AlertTriangle,
    CheckCircle2,
    ChevronRight,
    FileJson,
    Gauge,
    Layers,
    MoreHorizontal,
    Settings2,
    SlidersHorizontal,
    type LucideIcon,
    Plus,
    Crosshair,
    Download,
    History,
    Play,
    Pencil,
    Puzzle,
    RefreshCw,
    RotateCcw,
    ShieldAlert,
    ShieldCheck,
    Trash2,
    X,
} from 'lucide-react';
import { apiKeyListQueryOptions, channelListQueryOptions, groupListQueryOptions, modelListQueryOptions } from '@/api/queries';
import { ChannelType } from '@/api/channel';
import { apiRequest, ApiError } from '@/api/client';
import { normalizeRelayLog } from '@/api/endpoints/log';
import {
    DANGEROUS_PERMISSIONS,
    extensionQueryKeys,
    type DryRunResult,
    type ExtensionBinding,
    type ExtensionConfiguration,
    type ConfigurationImportResult,
    type ExtensionListItem,
    type ExtensionProviderInfo,
    type RoutingPolicyExportPayload,
    type RoutingPolicyImportResult,
    type RoutingPolicyRecord,
    type ScannedPackage,
    useAdminUIManifest,
    useApproveUIGrant,
    useCreateExtensionBinding,
    useDeleteExtensionBinding,
    useDeleteExtensionPolicy,
    useDryRunExtension,
    useEnableExtension,
    useExportExtensionPolicies,
    useExtensionAudits,
    useExtensionBindings,
    useExtensionDetail,
    useExtensionList,
    useExtensionMetrics,
    useExtensionPolicies,
    useExtensionProviders,
    useExtensionQuotas,
    useExtensionUIGrants,
    useExportExtensionConfiguration,
    useImportExtensionConfiguration,
    useImportExtensionPolicies,
    useInstallExtension,
    useRevokeUIGrant,
    useRollbackExtension,
    useSaveExtensionPolicy,
    useScanExtensions,
    useSelectExtensionProvider,
    useUninstallExtension,
    useUpdateExtensionConfig,
    useUpdateExtensionBinding,
    useUpdateExtensionPermissions,
} from '@/api/extensions';
import { ProgressiveBlurCard } from '@/components/common/ProgressiveBlurCard';
import { ListRequestError } from '@/components/common/ListRequestError';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { FloatingLayerContext } from '@/components/ui/floating-layer';
import { PageContent } from '@/components/common/PageContent';
import { toast } from '@/components/common/Toast';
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
import { Accordion, AccordionItem, AccordionTrigger } from '@/components/ui/accordion';
import {
    MorphingDialog,
    MorphingDialogClose,
    MorphingDialogContainer,
    MorphingDialogContent,
    MorphingDialogDescription,
    MorphingDialogOverlayLayer,
    MorphingDialogTitle,
    MorphingDialogTrigger,
} from '@/components/ui/morphing-dialog';
import { useMorphingDialog } from '@/components/ui/morphing-dialog-context';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Switch } from '@/components/ui/switch';
import {
    Select,
    SelectContent,
    SelectItem,
    SelectTrigger,
    SelectTriggerContent,
    SelectValue,
    selectTriggerClassName,
} from '@/components/ui/select';
import {
    Table,
    TableBody,
    TableCell,
    TableHead,
    TableHeader,
    TableRow,
} from '@/components/ui/table';
import {
    Tabs,
    TabsContent,
    TabsContents,
    TabsList,
    TabsTrigger,
} from '@/components/animate-ui/components/animate/tabs';
import {
    DeclarativeConfigForm,
    enterSafeUIMode,
    extensionRegistry,
    isSafeUIMode,
} from '@/extensions';
import { invalidConfigField } from '@/extensions/declarative-config';
import { useDryRunIntentStore, type DryRunIntent } from '@/extensions/dryrun-intent';
import { EASING, REDUCED_MOTION_TRANSITION, SPRING } from '@/lib/animations/fluid-transitions';
import './management-table.css';

function useManagementError() {
    const t = useTranslations('extensions');
    return (error: Error) => toast.error(error instanceof ApiError && error.status === 409
        ? t('revisionConflict') : error.message);
}

function ExtensionSection({ title, icon: Icon, expanded = false, inset = false, children }: {
    title: string;
    icon: LucideIcon;
    expanded?: boolean;
    inset?: boolean;
    children: ReactNode;
}) {
    const reduceMotion = useReducedMotion();
    const [open, setOpen] = useState(expanded);
    const [previousExpanded, setPreviousExpanded] = useState(expanded);
    if (previousExpanded !== expanded) {
        setPreviousExpanded(expanded);
        setOpen(expanded);
    }

    const collapsed = reduceMotion ? { opacity: 0 } : { height: 0, opacity: 0, filter: 'blur(4px)' };
    return (
        <Accordion type="single" collapsible value={open ? 'details' : ''} onValueChange={(value) => setOpen(!!value)}
            className={inset ? 'rounded-2xl border border-border' : 'rounded-3xl border border-border bg-card'}>
            <AccordionItem value="details">
                <AccordionTrigger className={inset
                    ? 'items-center rounded-2xl px-3 py-3 hover:bg-muted/30 hover:no-underline'
                    : 'items-center rounded-3xl px-4 py-4 text-base font-semibold hover:bg-muted/30 hover:no-underline'}>
                    <span className="flex min-w-0 items-center gap-2">
                        <Icon className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />{title}
                    </span>
                </AccordionTrigger>
                <AccordionPrimitive.Content forceMount inert={!open} data-slot="accordion-content" className="text-sm">
                    <AnimatePresence initial={false}>
                        {open && (
                            <motion.div
                                initial={collapsed}
                                animate={reduceMotion ? { opacity: 1 } : { height: 'auto', opacity: 1, filter: 'blur(0px)' }}
                                exit={collapsed}
                                transition={reduceMotion ? REDUCED_MOTION_TRANSITION : { duration: 0.24, ease: EASING.easeOutCubic }}
                                className="overflow-hidden"
                            >
                                <div className={inset ? 'space-y-3 px-3 pb-3 pt-1' : 'space-y-3 px-4 pb-4 pt-1'}>
                                    {children}
                                </div>
                            </motion.div>
                        )}
                    </AnimatePresence>
                </AccordionPrimitive.Content>
            </AccordionItem>
        </Accordion>
    );
}

function ConfigurationPanel() {
    const t = useTranslations('extensions');
    const reportError = useManagementError();
    const exportConfig = useExportExtensionConfiguration();
    const importConfig = useImportExtensionConfiguration();
    const [text, setText] = useState('');
    const [result, setResult] = useState<ConfigurationImportResult | null>(null);
    const handleImport = () => {
        let payload: ExtensionConfiguration;
        try {
            const parsed: unknown = JSON.parse(text);
            if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) throw new Error();
            payload = parsed as ExtensionConfiguration;
        } catch { toast.error(t('configuration.invalidJson')); return; }
        setResult(null);
        importConfig.mutate(payload, {
            onSuccess: (value) => { setResult(value); toast.success(t('configuration.imported')); },
            onError: reportError,
        });
    };
    return <ExtensionSection title={t('configuration.title')} icon={FileJson}>
        <div className="flex flex-wrap items-center justify-between gap-2">

            <Button variant="outline" size="sm" className="h-9 rounded-xl" disabled={exportConfig.isPending}
                onClick={() => exportConfig.mutate(undefined, {
                    onSuccess: (value) => {
                        const json = JSON.stringify(value, null, 2);
                        setText(json); setResult(null);
                        const url = URL.createObjectURL(new Blob([json], { type: 'application/json' }));
                        const link = document.createElement('a');
                        link.href = url; link.download = 'extension-configuration.json'; link.click();
                        URL.revokeObjectURL(url);
                    }, onError: reportError,
                })}><Download className="size-3.5" />{t('configuration.export')}</Button>
        </div>
        <p className="text-xs text-muted-foreground">{t('configuration.hint')}</p>
        <Label htmlFor="extension-configuration-json" className="text-xs">{t('configuration.json')}</Label>
        <textarea id="extension-configuration-json" value={text} onChange={(e) => { setText(e.target.value); setResult(null); }}
            className="min-h-32 w-full rounded-xl border border-input bg-transparent p-3 font-mono text-xs" />
        <div className="flex flex-wrap items-center justify-between gap-2">
            <Input type="file" accept=".json,application/json" aria-label={t('configuration.file')} className="max-w-xs text-xs"
                onChange={async (e) => {
                    const file = e.target.files?.[0];
                    if (file) {
                        try { setText(await file.text()); setResult(null); }
                        catch { toast.error(t('configuration.invalidJson')); }
                    }
                    e.target.value = '';
                }} />
            <Button size="sm" className="h-9 rounded-xl" disabled={!text.trim() || importConfig.isPending}
                onClick={handleImport}>{t('configuration.import')}</Button>
        </div>
        {result && <div role="status" className="space-y-1 text-xs">
            <p>{t('configuration.result', { extensions: result.applied_extensions?.length ?? 0,
                created: result.created_bindings?.length ?? 0, updated: result.updated_bindings?.length ?? 0 })}</p>
            {!!result.skipped_extensions?.length && <p className="text-amber-600 dark:text-amber-400">
                {t('configuration.skipped', { ids: result.skipped_extensions.join(', ') })}</p>}
        </div>}
    </ExtensionSection>;
}

function parseJSONObject(raw?: string): Record<string, unknown> {
    if (!raw) return {};
    try {
        const parsed = JSON.parse(raw) as unknown;
        return parsed && typeof parsed === 'object' && !Array.isArray(parsed)
            ? (parsed as Record<string, unknown>)
            : {};
    } catch {
        return {};
    }
}

function parseJSONStringArray(raw?: string): string[] {
    if (!raw) return [];
    try {
        const parsed = JSON.parse(raw) as unknown;
        return Array.isArray(parsed) ? parsed.filter((x): x is string => typeof x === 'string') : [];
    } catch {
        return [];
    }
}

function formatTimestamp(ts: number): string {
    if (!ts) return '—';
    const ms = ts > 1_000_000_000_000 ? ts : ts * 1000;
    return new Date(ms).toLocaleString();
}

function PermissionLabel({ permission }: { permission: string }) {
    const t = useTranslations('extensions.permissionNames');
    const key = permission.replaceAll('.', '_');
    return t.has(key) ? <span className="min-w-0 break-words" title={permission}>{t(key)}</span>
        : <code className="break-all">{permission}</code>;
}

// 整卡提供形变边界，管理入口、开关和快捷操作仍是独立的交互控件。
function InstalledExtensionSurface({ children }: { children: ReactNode }) {
    const { isOpen, uniqueId } = useMorphingDialog();
    const card = useRef<HTMLElement>(null);
    const className = 'relative flex min-w-0 flex-col gap-3 rounded-3xl border border-border bg-card transition-colors motion-reduce:transition-none hover:has-[>[role=button]:hover]:border-primary/50 has-[>[role=button]:active]:bg-primary/10 p-4 text-card-foreground';

    if (isOpen) {
        return <article inert className={cn(className, 'invisible')}>{children}</article>;
    }

    return (
        <motion.article
            ref={card}
            className={className}
            layoutId={`dialog-${uniqueId}`}
            layoutDependency={isOpen}
            onLayoutAnimationStart={() => card.current?.classList.add('will-change-transform')}
            onLayoutAnimationComplete={() => card.current?.classList.remove('will-change-transform')}
        >
            {children}
        </motion.article>
    );
}

function InstalledExtensionCard({ item, onBind, onTest }: {
    item: ExtensionListItem;
    onBind: () => void;
    onTest: () => void;
}) {
    const t = useTranslations('extensions');
    const tCommon = useTranslations('common');
    const reportError = useManagementError();
    const ext = item.extension;
    const manifest = parseJSONObject(ext.manifest_json);
    const configSchema = (manifest.configSchema ?? undefined) as Record<string, unknown> | undefined;
    const uiBlock = parseJSONObject(JSON.stringify(manifest.ui ?? {}));
    const uiClient = parseJSONObject(JSON.stringify(uiBlock.client ?? {}));
    const hasUIClient = Object.keys(uiBlock).length > 0;
    const supportedSurfaces = Array.isArray(uiClient.surfaces) ? uiClient.surfaces : [];
    const surfaces = (['admin', 'apikey'] as const).filter((key) => !supportedSurfaces.length || supportedSurfaces.includes(key));
    const description = (manifest.metadata as { description?: string } | undefined)?.description;
    const uiTrust = typeof uiClient.trust === 'string' ? uiClient.trust : 'declarative';
    const uiCapabilities = Array.isArray(uiClient.capabilities)
        ? uiClient.capabilities.filter((x): x is string => typeof x === 'string')
        : [];
    const grantedPerms = parseJSONStringArray(ext.granted_permissions_json);
    const requestedPerms = Array.isArray(manifest.permissions)
        ? manifest.permissions.filter((x): x is string => typeof x === 'string')
        : [];
    const allEditablePerms = Array.from(new Set([...requestedPerms, ...grantedPerms]));

    const detailQuery = useExtensionDetail(ext.id);
    const grantsQuery = useExtensionUIGrants(ext.id);
    const enableMutation = useEnableExtension();
    const updateConfigMutation = useUpdateExtensionConfig();
    const updatePermissionsMutation = useUpdateExtensionPermissions();
    const rollbackMutation = useRollbackExtension();
    const uninstallMutation = useUninstallExtension();
    const approveUIGrant = useApproveUIGrant();
    const revokeUIGrant = useRevokeUIGrant();

    const [surface, setSurface] = useState<'admin' | 'apikey'>(surfaces[0] ?? 'admin');
    const [configObj, setConfigObj] = useState<Record<string, unknown>>(() => parseJSONObject(ext.config_json));
    const [configText, setConfigText] = useState(() => ext.config_json || '{}');
    const [rollbackVersion, setRollbackVersion] = useState('');
    const [confirmUninstall, setConfirmUninstall] = useState(false);
    const [approveDialogOpen, setApproveDialogOpen] = useState(false);
    const [editingPerms, setEditingPerms] = useState(false);
    const [draftPerms, setDraftPerms] = useState<string[]>(grantedPerms);
    const [confirmDangerousPermsOpen, setConfirmDangerousPermsOpen] = useState(false);

    const grants = grantsQuery.data ?? [];
    const activeGrant = grants.find((g) => g.surface === surface && g.enabled);
    const availableSurfaces = (['admin', 'apikey'] as const).filter((key) =>
        surfaces.includes(key) || grants.some((g) => g.enabled && g.surface === key));
    const uiAssetDigest = item.ui_asset_digest || detailQuery.data?.ui_asset_digest || activeGrant?.asset_digest || '';
    const resolvedTrustMode: 'declarative' | 'isolated' | 'trusted-page' =
        uiTrust === 'trusted-page' || uiTrust === 'isolated' || uiTrust === 'declarative'
            ? uiTrust
            : 'declarative';
    const trustHint = resolvedTrustMode === 'trusted-page' ? 'installed.uiGrantWarning'
        : resolvedTrustMode === 'isolated' ? 'installed.uiGrantIsolatedHint' : 'installed.uiDeclarativeHint';
    const releases = detailQuery.data?.releases ?? [];
    const pluginRuntime = useSyncExternalStore(extensionRegistry.subscribeUI, () => extensionRegistry.getPluginInfo(ext.id));

    const handleFormConfigChange = (next: Record<string, unknown>) => {
        setConfigObj(next);
        setConfigText(JSON.stringify(next, null, 2));
    };

    const handleSaveConfig = () => {
        let parsed: Record<string, unknown>;
        try {
            const raw = JSON.parse(configText) as unknown;
            if (!raw || typeof raw !== 'object' || Array.isArray(raw)) {
                throw new Error(t('installed.invalidConfigJson'));
            }
            parsed = raw as Record<string, unknown>;
        } catch (err) {
            toast.error(err instanceof Error ? err.message : t('installed.invalidConfigJson'));
            return;
        }
        const invalid = invalidConfigField(configSchema, { ...(manifest.config as object), ...parsed });
        if (invalid) {
            toast.error(t('installed.invalidConfigField', { field: invalid }));
            return;
        }
        updateConfigMutation.mutate(
            { id: ext.id, config: parsed, expected_revision: ext.revision },
            {
                onSuccess: () => {
                    setConfigObj(parsed);
                    toast.success(t('installed.toast.configSaved'));
                },
                onError: reportError,
            },
        );
    };

    const submitPermissionsUpdate = () => {
        updatePermissionsMutation.mutate(
            { id: ext.id, permissions: draftPerms, expected_revision: ext.revision },
            {
                onSuccess: () => {
                    setEditingPerms(false);
                    setConfirmDangerousPermsOpen(false);
                    toast.success(t('installed.toast.permissionsSaved'));
                },
                onError: reportError,
            },
        );
    };

    const handleSavePermissions = () => {
        const addedDangerous = draftPerms.filter(
            (p) => DANGEROUS_PERMISSIONS.has(p) && !grantedPerms.includes(p),
        );
        if (addedDangerous.length > 0) {
            setConfirmDangerousPermsOpen(true);
            return;
        }
        submitPermissionsUpdate();
    };

    const handleApproveUI = () => {
        setApproveDialogOpen(true);
    };

    const confirmApproveUI = () => {
        approveUIGrant.mutate(
            {
                extension_id: ext.id,
                expected_revision: ext.revision,
                version: ext.version,
                surface,
                expected_asset_digest: uiAssetDigest || undefined,
                trust_mode: resolvedTrustMode,
                capabilities: uiCapabilities,
                enabled: true,
            },
            {
                onSuccess: () => {
                    setApproveDialogOpen(false);
                    toast.success(t('installed.toast.uiGranted'));
                },
                onError: reportError,
            },
        );
    };

    const handleRevokeUI = () => {
        revokeUIGrant.mutate(
            { id: ext.id, surface, expected_revision: ext.revision },
            {
                onSuccess: () => toast.success(t('installed.toast.uiRevoked')),
                onError: reportError,
            },
        );
    };

    const handleRollback = () => {
        if (!rollbackVersion) return;
        rollbackMutation.mutate(
            { id: ext.id, version: rollbackVersion, expected_revision: ext.revision },
            {
                onSuccess: () => toast.success(t('installed.toast.rolledBack')),
                onError: reportError,
            },
        );
    };

    const handleUninstall = () => {
        uninstallMutation.mutate({ id: ext.id, expected_revision: ext.revision }, {
            onSuccess: () => toast.success(t('installed.toast.uninstalled')),
            onError: reportError,
        });
    };

    return (
        <MorphingDialog>
            <InstalledExtensionSurface>
                <MorphingDialogTrigger disableLayoutAnimation className="group/card static flex flex-1 flex-col gap-2 rounded-xl after:absolute after:inset-0 after:rounded-3xl"
                    ariaLabel={`${t('installed.manage')}: ${ext.name || ext.id}`}>
                    <header className="flex min-h-7 items-center gap-2 pr-12">
                        <h3 className="min-w-0 truncate text-lg font-bold" title={ext.name || ext.id}>{ext.name || ext.id}</h3>
                        <span className="max-w-28 truncate rounded-full border border-border bg-muted px-2 py-0.5 text-xs font-semibold text-muted-foreground" title={ext.version}>
                            {ext.version}
                        </span>
                    </header>
                    <p className="-mt-1 truncate font-mono text-xs text-muted-foreground" title={ext.id}>{ext.id}</p>
                    {description && <p className="line-clamp-3 text-sm text-muted-foreground [overflow-wrap:anywhere]">{description}</p>}
                    {(!ext.enabled || !item.available || pluginRuntime) && (
                        <div className="flex flex-wrap items-center gap-1.5">
                            {!ext.enabled && <Badge variant="secondary">{t('installed.serverOff')}</Badge>}
                            {ext.enabled && !item.available && <Badge variant="destructive">{t('status.unavailable')}</Badge>}
                            {pluginRuntime && (
                                <Badge variant={pluginRuntime.status === 'active' ? 'secondary' : 'destructive'} className="text-[11px]">
                                    {t('installed.uiStatusLabel')}: {pluginRuntime.status === 'active' ? t('status.active') : t('status.failed')}
                                </Badge>
                            )}
                        </div>
                    )}
                    {ext.enabled && !item.available && item.unavailable_reason && (
                        <p className="break-all text-xs text-destructive">{t.has(`reasons.${item.unavailable_reason}`)
                            ? t(`reasons.${item.unavailable_reason}`) : item.unavailable_reason}</p>
                    )}
                    {pluginRuntime?.error && (
                        <p className="break-all text-xs text-destructive">{pluginRuntime.error}</p>
                    )}
                    <span className="mt-auto flex items-center gap-2 pt-1 text-sm font-medium text-muted-foreground transition-colors group-hover/card:text-foreground motion-reduce:transition-none">
                        <Settings2 className="size-4 shrink-0" aria-hidden="true" />{t('installed.manage')}
                        <ChevronRight className="ml-auto size-4 shrink-0" aria-hidden="true" />
                    </span>
                </MorphingDialogTrigger>
                <Label className="absolute right-4 top-3 flex size-9 cursor-pointer items-center justify-center" htmlFor={`ext-en-${ext.id}`}
                    title={t(ext.enabled ? 'installed.serverOn' : 'installed.serverOff')}>
                    <Switch
                        id={`ext-en-${ext.id}`}
                        aria-label={`${ext.name || ext.id}: ${t(ext.enabled ? 'installed.serverOn' : 'installed.serverOff')}`}
                        checked={ext.enabled}
                        disabled={enableMutation.isPending}
                        onCheckedChange={(checked) => {
                            enableMutation.mutate(
                                { id: ext.id, enabled: checked, expected_revision: ext.revision },
                                {
                                    onSuccess: () =>
                                        toast.success(
                                            checked
                                                ? t('installed.toast.enabled')
                                                : t('installed.toast.disabled'),
                                        ),
                                    onError: reportError,
                                },
                            );
                        }}
                    />
                </Label>
                {Array.isArray(manifest.hooks) && manifest.hooks.length > 0 && (
                    <div className="relative flex flex-wrap gap-2 border-t pt-3">
                        <Button variant="secondary" size="sm" className="flex-1" onClick={onBind}>
                            <Plus />{t('bindings.createTitle')}
                        </Button>
                        {manifest.hooks.some((hook) => REQUEST_STAGES.includes(hook)) && (
                            <Button variant="secondary" size="sm" className="flex-1" onClick={onTest}>
                                <Play />{t('tabs.dryRun')}
                            </Button>
                        )}
                    </div>
                )}
            </InstalledExtensionSurface>
            <MorphingDialogContainer>
                <MorphingDialogContent className="scrollbar max-h-full w-full scroll-pt-24 overflow-y-auto overscroll-contain rounded-3xl bg-card px-4 text-card-foreground motion-safe:will-change-transform sm:px-6 md:max-w-2xl">
                    <div className="sticky top-0 z-10 -mx-4 mb-4 px-4 pt-5 sm:-mx-6 sm:px-6">
                        <ProgressiveBlurCard />
                        <MorphingDialogTitle className="flex items-start justify-between gap-2">
                            <div className="min-w-0">
                                <h2 className="truncate text-2xl font-bold" title={ext.name || ext.id}>{ext.name || ext.id}</h2>
                                <p className="mt-1 truncate text-sm text-muted-foreground">{t('installed.manage')} · {ext.version}</p>
                            </div>
                            <MorphingDialogClose className="relative top-0 right-0 shrink-0" />
                        </MorphingDialogTitle>
                    </div>
                    <MorphingDialogDescription disableLayoutAnimation className="space-y-4 pb-6 [overflow-wrap:anywhere]">
                        {description && <p className="text-sm text-muted-foreground">{description}</p>}
                        <div className="break-all font-mono text-xs text-muted-foreground">{ext.id}@{ext.version}</div>
                        <div className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
                            <span>{t('installed.runtime')}: {ext.runtime || t('installed.runtimeNone')}</span>
                            <span className="break-all">{t('installed.digest')}: <code>{ext.content_digest}</code></span>
                        </div>
                        {(allEditablePerms.length > 0 || editingPerms) && (
                            <div className="space-y-2 rounded-2xl border border-border/80 bg-background/60 p-3">
                                <div className="flex flex-wrap items-center justify-between gap-2">
                                    <span className="text-sm font-semibold">{t('installed.permissions')}</span>
                                    <div className="flex items-center gap-2">
                                        {editingPerms ? (
                                            <>
                                                <Button
                                                    type="button"
                                                    size="sm"
                                                    variant="outline"
                                                    className="h-8 rounded-xl text-xs"
                                                    onClick={() => {
                                                        setDraftPerms(grantedPerms);
                                                        setEditingPerms(false);
                                                    }}
                                                >
                                                    {tCommon('cancel')}
                                                </Button>
                                                <Button
                                                    type="button"
                                                    size="sm"
                                                    className="h-8 rounded-xl text-xs"
                                                    disabled={updatePermissionsMutation.isPending}
                                                    onClick={handleSavePermissions}
                                                >
                                                    {t('installed.savePermissions')}
                                                </Button>
                                            </>
                                        ) : (
                                            <Button
                                                type="button"
                                                size="sm"
                                                variant="ghost"
                                                className="h-8 gap-1 rounded-xl text-xs"
                                                onClick={() => {
                                                    setDraftPerms(grantedPerms);
                                                    setEditingPerms(true);
                                                }}
                                            >
                                                <Pencil className="size-3" />
                                                {t('installed.editPermissions')}
                                            </Button>
                                        )}
                                    </div>
                                </div>
                                {editingPerms ? (
                                    <div className="flex flex-wrap gap-2">
                                        {allEditablePerms.map((perm) => {
                                            const dangerous = DANGEROUS_PERMISSIONS.has(perm);
                                            const checked = draftPerms.includes(perm);
                                            return (
                                                <label
                                                    key={perm}
                                                    className="flex min-h-8 min-w-0 cursor-pointer items-center gap-1.5 rounded-xl border border-border px-2.5 py-1 text-xs press-label motion-safe:pressed:scale-[0.98] hover:border-primary/50 hover:bg-muted/50 has-checked:border-primary/40 has-checked:bg-primary/5 motion-reduce:transition-none"
                                                >
                                                    <input
                                                        type="checkbox" className="size-3.5 shrink-0 accent-primary"
                                                        checked={checked}
                                                        onChange={(e) => {
                                                            setDraftPerms((prev) =>
                                                                e.target.checked
                                                                    ? Array.from(new Set([...prev, perm]))
                                                                    : prev.filter((p) => p !== perm),
                                                            );
                                                        }}
                                                    />
                                                    <PermissionLabel permission={perm} />
                                                    {dangerous && (
                                                        <Badge variant="destructive" className="px-1 py-0 text-[10px]">
                                                            {t('installed.dangerousBadge')}
                                                        </Badge>
                                                    )}
                                                </label>
                                            );
                                        })}
                                    </div>
                                ) : grantedPerms.length > 0 ? (
                                    <div className="flex flex-wrap gap-1.5">
                                        {grantedPerms.map((perm) => {
                                            const dangerous = DANGEROUS_PERMISSIONS.has(perm);
                                            return (
                                                <Badge
                                                    key={perm}
                                                    variant={dangerous ? 'destructive' : 'outline'}
                                                    className="max-w-full gap-1 whitespace-normal text-xs"
                                                >
                                                    {dangerous && <AlertTriangle className="size-3" />}
                                                    <PermissionLabel permission={perm} />
                                                    {dangerous && <span>({t('installed.dangerousBadge')})</span>}
                                                </Badge>
                                            );
                                        })}
                                    </div>
                                ) : (
                                    <p className="text-xs text-muted-foreground">{t('installed.noPermissions')}</p>
                                )}
                            </div>
                        )}

                        <AlertDialog open={confirmDangerousPermsOpen} onOpenChange={setConfirmDangerousPermsOpen}>
                            <AlertDialogContent>
                                <AlertDialogHeader>
                                    <AlertDialogTitle>{t('installed.dangerousPermsConfirmTitle')}</AlertDialogTitle>
                                    <AlertDialogDescription>
                                        {t('installed.dangerousPermsConfirmDesc')}
                                    </AlertDialogDescription>
                                </AlertDialogHeader>
                                <div className="flex flex-wrap gap-1.5">
                                    {draftPerms
                                        .filter((p) => DANGEROUS_PERMISSIONS.has(p) && !grantedPerms.includes(p))
                                        .map((p) => (
                                            <Badge key={p} variant="destructive" className="font-mono text-[10px]">
                                            <PermissionLabel permission={p} />
                                            </Badge>
                                        ))}
                                </div>
                                <AlertDialogFooter>
                                    <AlertDialogCancel>{tCommon('cancel')}</AlertDialogCancel>
                                    <AlertDialogAction variant="destructive" onClick={submitPermissionsUpdate}>
                                        {t('installed.savePermissions')}
                                    </AlertDialogAction>
                                </AlertDialogFooter>
                            </AlertDialogContent>
                        </AlertDialog>

                        {(hasUIClient || grants.some((g) => g.enabled)) && (
                            <div className="space-y-2 rounded-2xl border border-border/80 bg-muted/30 p-3">
                                <div className="flex flex-wrap items-center justify-between gap-2">
                                    <div className="flex flex-wrap items-center gap-2 text-sm font-semibold">
                                        {uiTrust === 'trusted-page' ? (
                                            <ShieldAlert className="size-4 text-amber-600 dark:text-amber-400" />
                                        ) : (
                                            <ShieldCheck className="size-4 text-primary" />
                                        )}
                                        <span>{t('installed.uiGrantTitle')}</span>
                                        <Badge variant="outline" className="text-[10px]">
                                            {hasUIClient ? uiTrust : activeGrant?.trust_mode}
                                        </Badge>
                                        <Badge variant={activeGrant ? 'secondary' : 'outline'} className="text-[10px]">
                                            {activeGrant ? t('installed.uiGranted') : t('installed.uiNotGranted')}
                                        </Badge>
                                    </div>
                                    <div className="flex flex-wrap items-center gap-2">
                                        <Select value={surface} onValueChange={(v) => setSurface(v as 'admin' | 'apikey')}>
                                            <SelectTrigger className="h-8 w-28 rounded-xl text-xs" aria-label={t('installed.uiSurface')}>
                                                <SelectValue />
                                            </SelectTrigger>
                                            <SelectContent>
                                                    {availableSurfaces.map((key) => <SelectItem key={key} value={key}>{t(`installed.surfaces.${key}`)}</SelectItem>)}
                                            </SelectContent>
                                        </Select>
                                        {hasUIClient && surfaces.includes(surface) && (!activeGrant || activeGrant.version !== ext.version || activeGrant.asset_digest !== uiAssetDigest) && (
                                            <Button
                                                type="button"
                                                size="sm"
                                                className="h-8 rounded-xl text-xs"
                                                disabled={approveUIGrant.isPending}
                                                onClick={handleApproveUI}
                                            >
                                                {t('installed.uiApprove')}
                                            </Button>
                                        )}
                                        {activeGrant && (
                                            <Button
                                                type="button"
                                                size="sm"
                                                variant="outline"
                                                className="h-8 rounded-xl text-xs"
                                                disabled={revokeUIGrant.isPending}
                                                onClick={handleRevokeUI}
                                            >
                                                {t('installed.uiRevoke')}
                                            </Button>
                                        )}
                                    </div>
                                </div>
                                {uiAssetDigest && (
                                    <div className="text-[11px] text-muted-foreground">
                                        {t('installed.uiDigest')}: <code className="font-mono break-all">{uiAssetDigest}</code>
                                    </div>
                                )}
                                <p className={uiTrust === 'trusted-page' ? 'text-xs text-amber-700 dark:text-amber-300' : 'text-xs text-muted-foreground'}>
                                    {t(trustHint)}
                                </p>
                            </div>
                        )}

                        <AlertDialog open={approveDialogOpen} onOpenChange={setApproveDialogOpen}>
                            <AlertDialogContent>
                                <AlertDialogHeader>
                                    <AlertDialogTitle>{t('installed.uiApproveDialogTitle')}</AlertDialogTitle>
                                    <AlertDialogDescription>
                                    {t(trustHint)}
                                    </AlertDialogDescription>
                                </AlertDialogHeader>
                                <dl className="space-y-2 rounded-2xl border border-border bg-muted/30 p-3 text-xs">
                                    <div className="flex flex-wrap justify-between gap-2">
                                        <dt className="text-muted-foreground">{t('audits.extension')}</dt>
                                        <dd className="font-mono font-semibold">{ext.id}@{ext.version}</dd>
                                    </div>
                                    <div className="flex flex-wrap justify-between gap-2">
                                        <dt className="text-muted-foreground">{t('installed.uiSurface')}</dt>
                                    <dd>{t(`installed.surfaces.${surface}`)}</dd>
                                    </div>
                                    <div className="flex flex-wrap justify-between gap-2">
                                        <dt className="text-muted-foreground">{t('installed.uiTrustMode')}</dt>
                                        <dd className="font-mono">{resolvedTrustMode}</dd>
                                    </div>
                                    <div className="flex flex-col gap-1">
                                        <dt className="text-muted-foreground">{t('installed.uiDigest')}</dt>
                                        <dd className="break-all font-mono text-[11px]">
                                            {uiAssetDigest || t('installed.uiDigestUnknown')}
                                        </dd>
                                    </div>
                                    <div className="flex flex-col gap-1">
                                        <dt className="text-muted-foreground">{t('installed.uiCapabilities')}</dt>
                                        <dd className="flex flex-wrap gap-1">
                                            {uiCapabilities.length > 0 ? (
                                                uiCapabilities.map((cap) => (
                                                    <Badge key={cap} variant="outline" className="font-mono text-[10px]">
                                                        {cap}
                                                    </Badge>
                                                ))
                                            ) : (
                                                <span className="text-muted-foreground">{t('installed.uiNoCapabilities')}</span>
                                            )}
                                        </dd>
                                    </div>
                                </dl>
                                <AlertDialogFooter>
                                    <AlertDialogCancel>{tCommon('cancel')}</AlertDialogCancel>
                                    <AlertDialogAction disabled={approveUIGrant.isPending} onClick={confirmApproveUI}>
                                        {t(resolvedTrustMode === 'trusted-page' ? 'installed.uiApproveConfirmAction' : 'installed.uiApprove')}
                                    </AlertDialogAction>
                                </AlertDialogFooter>
                            </AlertDialogContent>
                        </AlertDialog>

                        <div className="space-y-2 rounded-2xl border border-border/80 bg-background/60 p-3">
                            <div className="flex items-center justify-between gap-2">
                                <span className="text-sm font-semibold">{t('installed.configTitle')}</span>
                                <Button
                                    type="button"
                                    size="sm"
                                    className="h-8 rounded-xl text-xs"
                                    disabled={updateConfigMutation.isPending}
                                    onClick={handleSaveConfig}
                                >
                                    {t('installed.saveConfig')}
                                </Button>
                            </div>
                            <DeclarativeConfigForm
                                schema={configSchema}
                                value={configObj}
                                onChange={handleFormConfigChange}
                            />
                            <ExtensionSection inset expanded={!configSchema?.properties} title={t('installed.configJson')} icon={FileJson}>
                                <textarea
                                    id={`ext-cfg-json-${ext.id}`}
                                    aria-label={t('installed.configJson')} rows={5}
                                    value={configText}
                                    onChange={(e) => {
                                        setConfigText(e.target.value);
                                        try {
                                            const parsed = JSON.parse(e.target.value) as unknown;
                                            if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
                                                setConfigObj(parsed as Record<string, unknown>);
                                            }
                                        } catch {
                                            // 保留草稿文本，点击保存时校验。
                                        }
                                    }}
                                    className="w-full rounded-xl border border-input bg-background px-3 py-2 font-mono text-xs focus-visible:outline-2 focus-visible:outline-ring"
                                />
                            </ExtensionSection>
                        </div>

                        {releases.length > 1 && (
                            <div className="flex flex-wrap items-center gap-2 text-xs">
                                <History className="size-3.5 text-muted-foreground" />
                                <span className="text-muted-foreground">{t('installed.rollbackTitle')}</span>
                                <Select value={rollbackVersion} onValueChange={setRollbackVersion}>
                                    <SelectTrigger className="h-8 w-36 rounded-xl text-xs">
                                        <SelectValue placeholder={ext.version} />
                                    </SelectTrigger>
                                    <SelectContent>
                                        {releases
                                            .filter((r) => r.version !== ext.version)
                                            .map((r) => (
                                                <SelectItem key={r.id} value={r.version}>
                                                    {r.version}
                                                </SelectItem>
                                            ))}
                                    </SelectContent>
                                </Select>
                                <Button
                                    type="button"
                                    size="sm"
                                    variant="outline"
                                    className="h-8 rounded-xl text-xs"
                                    disabled={!rollbackVersion || rollbackMutation.isPending}
                                    onClick={handleRollback}
                                >
                                    {t('installed.rollback')}
                                </Button>
                            </div>
                        )}
                        <Button variant="ghost" className="text-destructive" size="sm" onClick={() => setConfirmUninstall(true)}>
                            <Trash2 className="size-4" />{t('installed.uninstall')}
                        </Button>
                    </MorphingDialogDescription>
                </MorphingDialogContent>
            </MorphingDialogContainer>
            <AlertDialog open={confirmUninstall} onOpenChange={setConfirmUninstall}>
                <AlertDialogContent>
                    <AlertDialogHeader>
                        <AlertDialogTitle>{t('installed.removeTitle', { name: ext.name || ext.id })}</AlertDialogTitle>
                        <AlertDialogDescription>{t('installed.removeHint')}</AlertDialogDescription>
                    </AlertDialogHeader>
                    <AlertDialogFooter>
                        <AlertDialogCancel>{tCommon('cancel')}</AlertDialogCancel>
                        <AlertDialogAction variant="destructive" disabled={uninstallMutation.isPending} onClick={handleUninstall}>
                            {t('installed.uninstall')}
                        </AlertDialogAction>
                    </AlertDialogFooter>
                </AlertDialogContent>
            </AlertDialog>
        </MorphingDialog>
    );
}

function DiscoveredPackageCard({ pkg, installed, onInstalled }: {
    pkg: ScannedPackage;
    installed?: ExtensionListItem['extension'];
    onInstalled: () => void;
}) {
    const tCommon = useTranslations('common');
    const t = useTranslations('extensions');
    const reportError = useManagementError();
    const installMutation = useInstallExtension();
    const manifestPerms = pkg.manifest.permissions ?? [];
    const currentPermissions = parseJSONStringArray(installed?.granted_permissions_json);
    const [selectedPerms, setSelectedPerms] = useState(() => manifestPerms.filter((p) =>
        installed ? currentPermissions.includes(p) : !DANGEROUS_PERMISSIONS.has(p)));
    const [enableOnInstall, setEnableOnInstall] = useState(installed?.enabled ?? true);
    const [review, setReview] = useState(false);
    const dangerous = selectedPerms.filter((p) => DANGEROUS_PERMISSIONS.has(p) && !currentPermissions.includes(p));
    const sameVersion = installed?.version === pkg.version;
    const action = installed ? t('discover.changeVersion', { version: pkg.version }) : t('discover.install');

    const togglePerm = (perm: string, checked: boolean) => {
        setSelectedPerms((prev) =>
            checked ? Array.from(new Set([...prev, perm])) : prev.filter((p) => p !== perm),
        );
    };

    const handleInstall = () => {
        installMutation.mutate(
            {
                id: pkg.id,
                version: pkg.version,
                expected_digest: pkg.content_digest,
                expected_revision: installed?.revision ?? 0,
                granted_permissions: selectedPerms,
                config: installed ? parseJSONObject(installed.config_json) : (pkg.manifest.config ?? {}),
                enable: enableOnInstall,
            },
            {
                onSuccess: () => {
                    toast.success(t(installed ? 'discover.updated' : 'discover.toast.installed'));
                    onInstalled();
                },
                onError: reportError,
            },
        );
    };

    return (
        <article className="flex min-w-0 flex-col gap-3 rounded-3xl border border-border bg-card p-4 text-card-foreground [overflow-wrap:anywhere]">
            <header className="space-y-1">
                <div className="flex flex-wrap items-center gap-2">
                    <h3 className="text-lg font-bold">{pkg.manifest.metadata.name || pkg.id}</h3>
                    <Badge variant="secondary" className="max-w-full whitespace-normal">{pkg.version}</Badge>
                    {pkg.has_server_code && <Badge variant="outline">{t('discover.hasServer')}</Badge>}
                    {pkg.has_ui && <Badge variant="outline">{t('discover.hasUi')}</Badge>}
                </div>
                <p className="font-mono text-xs text-muted-foreground">{pkg.id}</p>
                {pkg.manifest.metadata.description && (
                    <p className="text-sm text-muted-foreground">{pkg.manifest.metadata.description}</p>
                )}
                <p className="text-xs text-muted-foreground">{t('installed.digest')}: <code>{pkg.content_digest.slice(0, 20)}</code></p>
            </header>
            {sameVersion ? (
                <p className="text-sm font-medium text-destructive">{t('discover.digestConflict')}</p>
            ) : <>
                {installed && <p className="text-sm text-muted-foreground">{t('discover.keep', { version: installed.version })}</p>}
                {manifestPerms.length > 0 && (
                    <div className="space-y-1.5">
                        <div className="text-xs font-medium text-muted-foreground">{t('discover.permissions')}</div>
                        <div className="flex flex-wrap gap-2">
                            {manifestPerms.map((perm) => {
                                const dangerous = DANGEROUS_PERMISSIONS.has(perm);
                                const checked = selectedPerms.includes(perm);
                                return (
                                    <label
                                        key={perm}
                                        className="flex min-h-8 min-w-0 cursor-pointer items-center gap-1.5 rounded-xl border border-border px-2.5 py-1 text-xs press-label motion-safe:pressed:scale-[0.98] hover:border-primary/50 hover:bg-muted/50 has-checked:border-primary/40 has-checked:bg-primary/5 motion-reduce:transition-none"
                                    >
                                        <input
                                            type="checkbox" className="size-3.5 shrink-0 accent-primary"
                                            checked={checked}
                                            onChange={(e) => togglePerm(perm, e.target.checked)}
                                        />
                                        <PermissionLabel permission={perm} />
                                        {dangerous && (
                                            <Badge variant="destructive" className="px-1 py-0 text-[10px]">
                                                {t('installed.dangerousBadge')}
                                            </Badge>
                                        )}
                                    </label>
                                );
                            })}
                        </div>
                    </div>
                )}
                <div className="mt-auto flex flex-wrap items-center justify-between gap-3 border-t pt-3">
                    <div className="flex items-center gap-1.5">
                        <Label htmlFor={`disc-en-${pkg.id}-${pkg.version}`} className="text-xs text-muted-foreground">
                            {t('discover.enableOnInstall')}
                        </Label>
                        <Switch
                            id={`disc-en-${pkg.id}-${pkg.version}`}
                            checked={enableOnInstall}
                            onCheckedChange={setEnableOnInstall}
                        />
                    </div>
                    <Button
                        type="button"
                        size="sm"
                        disabled={installMutation.isPending}
                        onClick={() => installed || dangerous.length ? setReview(true) : handleInstall()}
                    >
                        <Download className="size-3.5" />
                        {action}
                    </Button>
                </div>
                <AlertDialog open={review} onOpenChange={setReview}>
                    <AlertDialogContent className="max-h-[85dvh] overflow-y-auto">
                        <AlertDialogHeader>
                            <AlertDialogTitle>{action} · {pkg.manifest.metadata.name || pkg.id}</AlertDialogTitle>
                            <AlertDialogDescription>
                                {installed && t('discover.keep', { version: installed.version })}
                                {dangerous.length > 0 && t('installed.dangerousPermsConfirmDesc')}
                            </AlertDialogDescription>
                        </AlertDialogHeader>
                        {dangerous.map((p) => <div key={p} className="text-sm text-destructive"><PermissionLabel permission={p} /> <code>{p}</code></div>)}
                        <AlertDialogFooter>
                            <AlertDialogCancel>{tCommon('cancel')}</AlertDialogCancel>
                            <AlertDialogAction disabled={installMutation.isPending} onClick={handleInstall}>{action}</AlertDialogAction>
                        </AlertDialogFooter>
                    </AlertDialogContent>
                </AlertDialog>
            </>}
        </article>
    );
}

type ResourceOption = { id: string; name: string };

function ResourcePicker({ label, options, value, onChange, loading, failed }: {
    label: string;
    options: ResourceOption[];
    value: string;
    onChange: (value: string) => void;
    loading?: boolean;
    failed?: boolean;
}) {
    const t = useTranslations('extensions.bindings');
    const [open, setOpen] = useState(false);
    const [search, setSearch] = useState('');
    const selected = options.find((item) => item.id === value);
    const query = search.trim();
    const matches = options.filter((item) =>
        `${item.name} ${item.id}`.toLowerCase().includes(query.toLowerCase()));
    const choose = (id: string) => {
        onChange(id);
        setOpen(false);
    };
    return (
        <div className="min-w-0 space-y-2">
            <Label className="text-sm">{label}</Label>
            <Popover open={open} onOpenChange={(next) => { setOpen(next); setSearch(''); }}>
                <PopoverTrigger data-size="default" data-placeholder={value ? undefined : ""}
                    aria-label={`${label}: ${selected?.name || value || t('choose')}`}
                    className={cn(selectTriggerClassName, 'w-full')}>
                    <SelectTriggerContent>
                        <span className="truncate">{selected?.name || value || t('choose')}</span>
                    </SelectTriggerContent>
                </PopoverTrigger>
                <PopoverContent className="w-[var(--radix-popover-trigger-width)] max-w-[calc(100vw-2rem)] space-y-2 p-2">
                    <Input aria-label={label} placeholder={t('search')} value={search} onChange={(e) => setSearch(e.target.value)}
                        onKeyDown={(e) => {
                            if (e.key !== 'Enter' || e.nativeEvent.isComposing) return;
                            e.preventDefault();
                            if (matches.length === 1) choose(matches[0].id);
                        }} />
                    <div className="max-h-56 space-y-1 overflow-y-auto">
                        {matches.map((item) => (
                            <button key={item.id} type="button" className="action-row block w-full rounded-lg px-3 py-2 text-left text-sm break-all hover:bg-muted focus-visible:bg-muted"
                                onClick={() => choose(item.id)}>
                                {item.name || item.id}
                                {item.name && item.name !== item.id && <span className="ml-2 text-xs text-muted-foreground">{item.id}</span>}
                            </button>
                        ))}
                        {!matches.length && <p role="status" className="p-2 text-xs text-muted-foreground">{t(loading ? 'loading' : failed ? 'loadFailed' : 'noMatch')}</p>}
                        {query && !options.some((item) => item.id === query) && (
                            <Button type="button" variant="ghost" className="w-full justify-start text-sm" onClick={() => choose(query)}>
                                <span className="truncate">{t('manual', { value: query })}</span>
                            </Button>
                        )}
                    </div>
                </PopoverContent>
            </Popover>
        </div>
    );
}

function ScopePicker({ scope, value, onChange }: {
    scope: ExtensionBinding['scope_type'];
    value: string;
    onChange: (value: string) => void;
}) {
    const t = useTranslations('extensions.bindings');
    const channels = useQuery({ ...channelListQueryOptions, enabled: scope === 'channel' });
    const groups = useQuery({ ...groupListQueryOptions, enabled: scope === 'group' });
    const keys = useQuery({ ...apiKeyListQueryOptions, enabled: scope === 'api_key' });
    const models = useQuery({ ...modelListQueryOptions, enabled: scope === 'model' });
    if (scope === 'global' || scope === 'composite') return null;
    const query = { channel: channels, group: groups, api_key: keys, model: models }[scope];
    const options = (query.data ?? []).flatMap((row) => {
        const id = 'id' in row ? row.id : row.name;
        return id == null ? [] : [{ name: row.name, id: String(id) }];
    });
    return <ResourcePicker label={t(`scopes.${scope}`)} options={options} value={value} onChange={onChange}
        loading={query.isLoading} failed={query.isError} />;
}

function ConfirmDelete({ name, pending, onConfirm }: { name: string; pending: boolean; onConfirm: () => void }) {
    const t = useTranslations('extensions.bindings');
    return (
        <AlertDialog>
            <AlertDialogTrigger asChild>
                <Button type="button" variant="ghost" size="sm" className="size-9 rounded-lg text-destructive"
                    aria-label={t('deleteNamed', { name })} disabled={pending}>
                    <Trash2 className="size-4" />
                </Button>
            </AlertDialogTrigger>
            <AlertDialogContent>
                <AlertDialogHeader>
                    <AlertDialogTitle>{t('deleteNamed', { name })}</AlertDialogTitle>
                    <AlertDialogDescription>{t('deleteHint')}</AlertDialogDescription>
                </AlertDialogHeader>
                <AlertDialogFooter>
                    <AlertDialogCancel>{t('cancel')}</AlertDialogCancel>
                    <AlertDialogAction variant="destructive" disabled={pending} onClick={onConfirm}>{t('delete')}</AlertDialogAction>
                </AlertDialogFooter>
            </AlertDialogContent>
        </AlertDialog>
    );
}

function useEditLayoutId() {
    const panelId = useId();
    const reduceMotion = useReducedMotion();
    return (id?: string | number) => reduceMotion || id === undefined ? undefined : `${panelId}-edit-${id}`;
}

function ExtensionEditButton({ layoutId, editing, onClick }: { layoutId?: string; editing: boolean; onClick: () => void }) {
    const t = useTranslations('extensions.bindings');
    // 保留按钮供浮层归还焦点，只让内层参与形变，避免回收时撑宽表格。
    return (
        <Button
            type="button"
            variant="ghost"
            size="icon"
            className="overflow-clip rounded-lg"
            aria-label={t('edit')}
            aria-haspopup="dialog"
            aria-expanded={editing}
            onClick={onClick}
        >
            {!editing && (
                <motion.span
                    layoutId={layoutId}
                    layoutDependency={false}
                    transition={SPRING.morph}
                    className="inline-flex size-full items-center justify-center rounded-[inherit]"
                >
                    <Pencil className="size-3.5" />
                </motion.span>
            )}
        </Button>
    );
}

function ExtensionEditorDialog({ layoutId, title, subtitle, panelClassName, isPending, error, submitLabel, onSubmit, onClose, children }: {
    layoutId?: string;
    title: string;
    subtitle?: string;
    panelClassName: string;
    isPending: boolean;
    error?: string;
    submitLabel: string;
    onSubmit: () => void;
    onClose: () => void;
    children: ReactNode;
}) {
    const t = useTranslations('extensions.bindings');
    const tCommon = useTranslations('common');
    const titleId = useId();
    // AnimatePresence 退场期间仍保留原表单，此时不能再响应回车或第二次点击。
    const isPresent = useIsPresent();
    const disabled = !isPresent || isPending;

    return (
        <FloatingLayerContext value={80}>
            <MorphingDialogOverlayLayer
                layoutId={layoutId}
                ariaLabelledBy={titleId}
                dismissOnClickOutside={false}
                onClose={() => { if (!disabled) onClose(); }}
                panelClassName={cn('flex flex-col overflow-hidden', panelClassName)}
            >
                <form inert={!isPresent} className="flex min-h-0 flex-1 flex-col" onSubmit={(event) => {
                    event.preventDefault();
                    if (!disabled) onSubmit();
                }}>
                    <div className="scrollbar flex min-h-0 flex-1 scroll-pt-24 flex-col overflow-y-auto overscroll-contain px-4 pb-3 sm:px-6">
                        <div className="sticky top-0 z-10 -mx-4 mb-4 flex shrink-0 items-start justify-between gap-2 px-4 pt-4 sm:-mx-6 sm:px-6 sm:pt-6">
                            <ProgressiveBlurCard />
                            <div className="space-y-0.5">
                                <h3 id={titleId} className="text-lg font-bold text-card-foreground">{title}</h3>
                                {subtitle && <p className="text-xs text-muted-foreground">{subtitle}</p>}
                            </div>
                            <button
                                type="button"
                                onClick={onClose}
                                disabled={disabled}
                                aria-label={tCommon('close')}
                                className="pressable -mt-1 -mr-1 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring inline-flex size-9 shrink-0 items-center justify-center rounded-xl text-muted-foreground enabled:hover:bg-muted enabled:hover:text-foreground disabled:opacity-50"
                            >
                                <X className="size-4" aria-hidden="true" />
                            </button>
                        </div>
                        {children}
                    </div>
                    <div className="mx-4 shrink-0 space-y-3 border-t border-border/50 py-4 sm:mx-6 sm:pb-6">
                        {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
                        <div className="flex justify-end gap-2">
                            <Button type="button" variant="outline" onClick={onClose} disabled={disabled}>{t('cancel')}</Button>
                            <Button type="submit" disabled={disabled}>{submitLabel}</Button>
                        </div>
                    </div>
                </form>
            </MorphingDialogOverlayLayer>
        </FloatingLayerContext>
    );
}

type BindingDraft = { extensionId: string; record?: ExtensionBinding };

function BindingEditor({ extensions, draft, layoutId, onClose }: {
    extensions: ExtensionListItem[];
    draft: BindingDraft;
    layoutId?: string;
    onClose: () => void;
}) {
    const t = useTranslations('extensions');
    const reportError = useManagementError();
    const createBinding = useCreateExtensionBinding();
    const updateBinding = useUpdateExtensionBinding();
    const editing = draft.record;
    const isPending = createBinding.isPending || updateBinding.isPending;
    const [extensionId, setExtensionId] = useState(draft.extensionId);
    const [scopeType, setScopeType] = useState<ExtensionBinding['scope_type']>(editing?.scope_type ?? 'channel');
    const [scopeId, setScopeId] = useState(editing?.scope_id ?? '');
    const [mode, setMode] = useState<ExtensionBinding['mode']>(editing?.mode ?? 'enforce');
    const [onMismatch, setOnMismatch] = useState<ExtensionBinding['on_mismatch']>(editing?.on_mismatch ?? 'skip_candidate');
    const [required, setRequired] = useState(editing?.required ?? false);
    const [enabled, setEnabled] = useState(editing?.enabled ?? true);
    const [matchJson, setMatchJson] = useState(editing?.match_json ?? '');
    const [quotaJson, setQuotaJson] = useState(editing?.quota_json ?? '');
    const [configOverrideJson, setConfigOverrideJson] = useState(editing?.config_override_json ?? '');
    const [error, setError] = useState('');
    const quota = parseJSONObject(quotaJson);
    const updateQuota = (key: 'accountRef' | 'maxCalls', value: string) => {
        const next = { ...quota };
        if (!value) delete next[key];
        else next[key] = key === 'maxCalls' ? Number(value) : value;
        setQuotaJson(Object.keys(next).length ? JSON.stringify(next) : '');
    };
    const needsScope = scopeType !== 'global' && scopeType !== 'composite';
    const handleCreate = () => {
        if (!extensionId.trim()) return setError(t('bindings.pickExtension'));
        if (needsScope && (!scopeId.trim() || (scopeType !== 'model' && !/^[1-9]\d*$/.test(scopeId.trim())))) {
            return setError(t('bindings.pickScope', { scope: t(`bindings.scopes.${scopeType}`) }));
        }
        if (scopeType === 'composite' && !matchJson.trim()) return setError(t('bindings.pickMatch'));
        for (const [key, value] of [['matchJson', matchJson], ['quotaJson', quotaJson], ['configOverrideJson', configOverrideJson]]) {
            if (!value.trim()) continue;
            try {
                const parsed = JSON.parse(value);
                if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) throw new Error();
            } catch {
                return setError(t('bindings.badJson', { field: t(`bindings.${key}`) }));
            }
        }
        if (quotaJson.trim() && (typeof quota.accountRef !== 'string' || !quota.accountRef.trim() ||
            typeof quota.maxCalls !== 'number' || !Number.isSafeInteger(quota.maxCalls) || quota.maxCalls < 1)) {
            return setError(t('bindings.badQuota'));
        }
        setError('');
        const ext = extensions.find(({ extension }) => extension.id === extensionId.trim())?.extension;
        if (configOverrideJson.trim()) {
            const override = parseJSONObject(configOverrideJson);
            const manifest = parseJSONObject(ext?.manifest_json);
            const invalid = invalidConfigField(manifest.configSchema as Record<string, unknown> | undefined, {
                ...(manifest.config as object), ...parseJSONObject(ext?.config_json), ...override,
            });
            if (invalid) {
                toast.error(t('installed.invalidConfigField', { field: invalid }));
                return;
            }
        }
        const payload = {
            extension_id: extensionId.trim(),
            scope_type: scopeType,
            scope_id: needsScope ? scopeId.trim() : '',
            mode,
            on_mismatch: onMismatch,
            required,
            enabled,
            match_json: matchJson.trim(),
            quota_json: quotaJson.trim(),
            config_override_json: configOverrideJson.trim(),
        };
        const options = {
            onSuccess: () => {
                toast.success(t(editing ? 'bindings.toast.updated' : 'bindings.toast.created'));
                onClose();
            },
            onError: reportError,
        };
        if (editing) updateBinding.mutate({ id: editing.id, payload: { ...payload, expected_revision: editing.revision } }, options);
        else createBinding.mutate({ ...payload, expected_revision: ext?.revision ?? 0 }, options);
    };

    return (
        <ExtensionEditorDialog
            layoutId={layoutId}
            title={t(editing ? 'bindings.editTitle' : 'bindings.createTitle')}
            panelClassName="w-full max-w-[680px]"
            isPending={isPending}
            error={error}
            submitLabel={t(editing ? 'bindings.save' : 'bindings.create')}
            onSubmit={handleCreate}
            onClose={onClose}
        >
            <div className="shrink-0 space-y-4">
                <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
                    <ResourcePicker label={t('bindings.extensionId')} value={extensionId} onChange={setExtensionId}
                        options={extensions.map(({ extension }) => ({ id: extension.id, name: extension.name }))} />
                    <div className="min-w-0 space-y-2">
                        <Label className="text-sm">{t('bindings.scopeType')}</Label>
                        <Select value={scopeType} onValueChange={(v) => { setScopeType(v as ExtensionBinding['scope_type']); setScopeId(''); }}>
                            <SelectTrigger aria-label={t('bindings.scopeType')} className="w-full">
                                <SelectValue />
                            </SelectTrigger>
                            <SelectContent>
                                <SelectItem value="global">{t('bindings.scopes.global')}</SelectItem>
                                <SelectItem value="channel">{t('bindings.scopes.channel')}</SelectItem>
                                <SelectItem value="group">{t('bindings.scopes.group')}</SelectItem>
                                <SelectItem value="model">{t('bindings.scopes.model')}</SelectItem>
                                <SelectItem value="api_key">{t('bindings.scopes.api_key')}</SelectItem>
                                <SelectItem value="composite">{t('bindings.scopes.composite')}</SelectItem>
                            </SelectContent>
                        </Select>
                    </div>
                    <ScopePicker key={scopeType} scope={scopeType} value={scopeId} onChange={setScopeId} />
                    <div className="min-w-0 space-y-2">
                        <Label className="text-sm">{t('bindings.mode')}</Label>
                        <Select value={mode} onValueChange={(v) => setMode(v as ExtensionBinding['mode'])}>
                            <SelectTrigger aria-label={t('bindings.mode')} className="w-full">
                                <SelectValue />
                            </SelectTrigger>
                            <SelectContent>
                                <SelectItem value="enforce">{t('bindings.modes.enforce')}</SelectItem>
                                <SelectItem value="observe">{t('bindings.modes.observe')}</SelectItem>
                            </SelectContent>
                        </Select>
                    </div>
                    <div className="min-w-0 space-y-2">
                        <Label className="text-sm">{t('bindings.onMismatch')}</Label>
                        <Select value={onMismatch} onValueChange={(v) => setOnMismatch(v as ExtensionBinding['on_mismatch'])}>
                            <SelectTrigger aria-label={t('bindings.onMismatch')} className="w-full">
                                <SelectValue />
                            </SelectTrigger>
                            <SelectContent>
                                <SelectItem value="skip_candidate">{t('bindings.onMismatches.skip_candidate')}</SelectItem>
                                <SelectItem value="reject_request">{t('bindings.onMismatches.reject_request')}</SelectItem>
                            </SelectContent>
                        </Select>
                    </div>
                    <div className="flex items-end pb-1">
                        <div className="flex items-center gap-2">
                            <Switch id="binding-required" checked={required} onCheckedChange={setRequired} />
                            <Label htmlFor="binding-required" className="text-sm">{t('bindings.required')}</Label>
                        </div>
                    </div>
                    <div className="flex items-center gap-2">
                        <Switch id="binding-enabled" checked={enabled} onCheckedChange={setEnabled} />
                        <Label htmlFor="binding-enabled" className="text-sm">{t('bindings.enable')}</Label>
                    </div>
                </div>
                <p className="text-sm text-muted-foreground">{t(mode === 'observe' ? 'bindings.observeHint'
                    : required ? 'bindings.requiredHint' : 'bindings.enforceHint')}</p>
                {scopeType === 'global' && <p className="text-sm text-amber-700 dark:text-amber-300">{t('bindings.globalHint')}</p>}
                <ExtensionSection inset expanded={!!editing?.quota_json} title={t('bindings.quota')} icon={Gauge}>
                    <p className="text-xs text-muted-foreground">{t('bindings.quotaHint')}</p>
                    <div className="grid gap-3 sm:grid-cols-2">
                        <Label className="flex-col items-start">{t('bindings.accountRef')}
                            <Input value={String(quota.accountRef ?? '')} onChange={(e) => updateQuota('accountRef', e.target.value)} />
                        </Label>
                        <Label className="flex-col items-start">{t('bindings.maxCalls')}
                            <Input type="number" min="1" step="1" value={String(quota.maxCalls ?? '')} onChange={(e) => updateQuota('maxCalls', e.target.value)} />
                        </Label>
                    </div>
                    {quotaJson && <Button type="button" variant="outline" size="sm" onClick={() => setQuotaJson('')}>{t('bindings.clearQuota')}</Button>}
                </ExtensionSection>
                <ExtensionSection inset title={t('bindings.advanced')} icon={SlidersHorizontal}
                    expanded={scopeType === 'composite' || !!editing?.match_json || !!editing?.config_override_json}>
                    <div className="grid gap-3 lg:grid-cols-3">
                        <div className="min-w-0 space-y-2">
                            <Label htmlFor="binding-matchJson" className="text-sm">{t('bindings.matchJson')}</Label>
                            <Input id="binding-matchJson"
                                value={matchJson}
                                onChange={(e) => setMatchJson(e.target.value)}
                                placeholder='{"channel_ids":[1]}'
                                className="h-9 rounded-xl font-mono text-xs"
                            />
                        </div>
                        <div className="min-w-0 space-y-2">
                            <Label htmlFor="binding-quotaJson" className="text-sm">{t('bindings.quotaJson')}</Label>
                            <Input id="binding-quotaJson"
                                value={quotaJson}
                                onChange={(e) => setQuotaJson(e.target.value)}
                                placeholder='{"accountRef":"demo","maxCalls":100}'
                                className="h-9 rounded-xl font-mono text-xs"
                            />
                        </div>
                        <div className="min-w-0 space-y-2">
                            <Label htmlFor="binding-configOverrideJson" className="text-sm">{t('bindings.configOverrideJson')}</Label>
                            <Input id="binding-configOverrideJson"
                                value={configOverrideJson}
                                onChange={(e) => setConfigOverrideJson(e.target.value)}
                                placeholder="{}"
                                className="h-9 rounded-xl font-mono text-xs"
                            />
                        </div>
                    </div>
                </ExtensionSection>
            </div>
        </ExtensionEditorDialog>
    );
}

function BindingsPanel({ extensions, draft, setDraft }: {
    extensions: ExtensionListItem[];
    draft: BindingDraft | null;
    setDraft: (draft: BindingDraft | null) => void;
}) {
    const t = useTranslations('extensions');
    const editLayoutId = useEditLayoutId();
    const bindingsQuery = useExtensionBindings();
    const updateBinding = useUpdateExtensionBinding();
    const deleteBinding = useDeleteExtensionBinding();
    const reportError = useManagementError();
    const [invalidOnly, setInvalidOnly] = useState(false);
    const bindings = (bindingsQuery.data ?? []).filter((b) => !invalidOnly || b.valid === false);

    return (
        <div className="space-y-4">
            <section className="@container/management rounded-3xl border border-border bg-card p-4">
                <div className="mb-3 flex flex-wrap items-center justify-between gap-3">
                    <Button onClick={() => setDraft({ extensionId: '' })}>
                        <Plus className="size-4" />{t('bindings.createTitle')}
                    </Button>
                    <div className="flex items-center gap-2">
                        <Switch id="binding-invalid-only" checked={invalidOnly} onCheckedChange={setInvalidOnly} />
                        <Label htmlFor="binding-invalid-only" className="text-xs">{t('bindings.invalidOnly')}</Label>
                    </div>
                </div>
                {bindingsQuery.isLoading ? <p role="status">{t('bindings.loading')}</p> : bindingsQuery.isError ? (
                    <ListRequestError description={t('bindings.loadFailed')} retryLabel={t('refresh')} onRetry={bindingsQuery.refetch} />
                ) : bindings.length === 0 ? (
                    <p className="py-8 text-center text-sm text-muted-foreground">{t(invalidOnly ? 'bindings.noneInvalid' : 'bindings.empty')}</p>
                ) : (
                    <Table className="management-table">
                        <TableHeader>
                            <TableRow>
                                <TableHead>{t('bindings.id')}</TableHead>
                                <TableHead>{t('bindings.extensionId')}</TableHead>
                                <TableHead>{t('bindings.scopeType')}</TableHead>
                                <TableHead>{t('bindings.mode')}</TableHead>
                                <TableHead>{t('bindings.onMismatch')}</TableHead>
                                <TableHead>{t('bindings.status')}</TableHead>
                                <TableHead className="text-right">{t('bindings.actions')}</TableHead>
                            </TableRow>
                        </TableHeader>
                        <TableBody>
                            {bindings.map((b) => (
                                <TableRow key={b.id}>
                                    <TableCell className="font-mono text-xs @max-3xl/management:hidden">{b.id}</TableCell>
                                    <TableCell className="management-name text-sm">
                                        {extensions.find(({ extension }) => extension.id === b.extension_id)?.extension.name || b.extension_id}
                                        <span className="ml-2 font-mono text-xs font-normal text-muted-foreground @3xl/management:hidden">#{b.id}</span>
                                    </TableCell>
                                    <TableCell className="text-xs" data-label={t('bindings.scopeType')}>
                                        {t.has(`bindings.scopes.${b.scope_type}`) ? t(`bindings.scopes.${b.scope_type}`) : b.scope_type}
                                        {b.scope_id ? `:${b.scope_id}` : ''}
                                    </TableCell>
                                    <TableCell className="text-xs" data-label={t('bindings.mode')}>
                                        <Badge variant="outline" className="text-[10px]" title={b.mode}>
                                            {t.has(`bindings.modes.${b.mode}`) ? t(`bindings.modes.${b.mode}`) : b.mode}
                                        </Badge>
                                        {b.required && <Badge variant="secondary" className="ml-1 text-[10px]">{t('bindings.required')}</Badge>}
                                    </TableCell>
                                    <TableCell className="text-xs" data-label={t('bindings.onMismatch')} title={b.on_mismatch}>
                                        {t.has(`bindings.onMismatches.${b.on_mismatch}`) ? t(`bindings.onMismatches.${b.on_mismatch}`) : b.on_mismatch}
                                    </TableCell>
                                    <TableCell className="management-status text-xs">
                                        <Badge variant={b.valid === false ? 'destructive' : 'outline'} className="text-[10px]">
                                            {b.status_reason
                                                ? (t.has(`bindings.reasons.${b.status_reason}`) ? t(`bindings.reasons.${b.status_reason}`) : b.status_reason)
                                                : t(b.enabled ? 'status.enabled' : 'status.disabled')}
                                        </Badge>
                                    </TableCell>
                                    <TableCell className="management-actions text-right">
                                        <ExtensionEditButton layoutId={editLayoutId(b.id)} editing={draft?.record?.id === b.id}
                                            onClick={() => setDraft({ extensionId: b.extension_id, record: b })} />
                                        {b.enabled && b.valid === false && <Button type="button" variant="ghost" size="sm" className="h-7 rounded-lg text-xs"
                                            disabled={updateBinding.isPending} onClick={() => updateBinding.mutate({ id: b.id, payload: { enabled: false, expected_revision: b.revision } }, {
                                                onSuccess: () => { toast.success(t('bindings.toast.updated')); }, onError: reportError,
                                            })}>{t('bindings.disable')}</Button>}
                                        <ConfirmDelete name={`${b.extension_id} #${b.id}`} pending={deleteBinding.isPending}
                                            onConfirm={() =>
                                                deleteBinding.mutate({ id: b.id, expected_revision: b.revision }, {
                                                    onSuccess: () => { toast.success(t('bindings.toast.deleted')); },
                                                    onError: reportError,
                                                })
                                            } />
                                    </TableCell>
                                </TableRow>
                            ))}
                        </TableBody>
                    </Table>
                )}
            </section>
            <ConfigurationPanel />
            <AnimatePresence>
                {draft && (
                    <BindingEditor key={draft.record?.id ?? `new-${draft.extensionId}`} extensions={extensions}
                        draft={draft} layoutId={editLayoutId(draft.record?.id)} onClose={() => setDraft(null)} />
                )}
            </AnimatePresence>
        </div>
    );
}

const DRY_RUN_PROTOCOLS = [
    ChannelType.OpenAIResponse,
    ChannelType.OpenAIChat,
    'normalized',
    ChannelType.Anthropic,
];

const REQUEST_STAGES = [
    'onRequestReceived', 'onRequestParsed', 'onSessionResolved', 'beforeRoute', 'beforeCandidate',
    'beforeOutboundTransform', 'onOutboundRequest', 'beforeDispatch',
];

type TestSource = 'manual' | 'history' | 'id';

function DryRunPanel({ extensions, initialId, active }: {
    extensions: ExtensionListItem[];
    initialId?: string;
    active: boolean;
}) {
    const t = useTranslations('extensions');
    const tLogStatus = useTranslations('log.status');
    const reportError = useManagementError();
    const dryRunMutation = useDryRunExtension();
    const intent = useDryRunIntentStore((s) => s.intent);
    const clearIntent = useDryRunIntentStore((s) => s.clearIntent);

    const [source, setSource] = useState<TestSource>('manual');
    const fromLog = source !== 'manual';
    const recentLogsQuery = useQuery({
        queryKey: ['logs', 'dryrun-picker'],
        queryFn: async () => {
            const rows = await apiRequest<unknown[] | null>('/api/v1/log/list', {
                params: { page: 1, page_size: 20 },
            });
            return (rows ?? []).map(normalizeRelayLog);
        },
        enabled: active && source === 'history',
        staleTime: 0,
    });
    const recentLogs = recentLogsQuery.data ?? [];

    const [extensionIdInput, setExtensionIdInput] = useState<string | null>(initialId ?? null);
    const [version, setVersion] = useState('');
    const [compareVersion, setCompareVersion] = useState('');
    const [stage, setStage] = useState('');
    const [protocol, setProtocol] = useState<string>(DRY_RUN_PROTOCOLS[0]);
    const [requestId, setRequestId] = useState('');
    const [attemptIndex, setAttemptIndex] = useState('');
    const [requestModel, setRequestModel] = useState('');
    const [channelId, setChannelId] = useState('');
    const [quotaSnapshotText, setQuotaSnapshotText] = useState('');
    const [bodyText, setBodyText] = useState('{\n  "model": "gpt-4o",\n  "input": []\n}');
    const [result, setResult] = useState<DryRunResult | null>(null);
    const [appliedIntent, setAppliedIntent] = useState<DryRunIntent | null>(null);
    const [error, setError] = useState('');

    if (intent && intent !== appliedIntent) {
        setSource('id');
        setStage('');
        setResult(null);
        setError('');
        setAppliedIntent(intent);
        setRequestId(String(intent.requestId));
        setAttemptIndex(intent.attemptIndex != null ? String(intent.attemptIndex) : '0');
        if (intent.protocol && (DRY_RUN_PROTOCOLS as string[]).includes(intent.protocol)) {
            setProtocol(intent.protocol);
        }
        setRequestModel(intent.requestModel ?? '');
        setChannelId(intent.channelId && intent.channelId > 0 ? String(intent.channelId) : '');
        setExtensionIdInput(intent.extensionId ?? null);
    }

    useEffect(() => {
        if (!intent || appliedIntent !== intent) return;
        const timer = setTimeout(() => {
            clearIntent();
        }, 0);
        return () => clearTimeout(timer);
    }, [intent, appliedIntent, clearIntent]);

    const extensionId = extensionIdInput ?? (extensions[0]?.extension.id ?? '');
    const ext = extensions.find((item) => item.extension.id === extensionId)?.extension;
    const hooks = parseJSONObject(ext?.manifest_json).hooks;
    const manualOnly = fromLog && Array.isArray(hooks) && hooks.includes('onOutboundRequest');
    const stages = REQUEST_STAGES.filter((key) => !fromLog || key !== 'onOutboundRequest');
    const defaultStage = stages.find((key) => Array.isArray(hooks) && hooks.includes(key)) ?? 'beforeDispatch';
    const selectedStage = stage && stages.includes(stage) ? stage : defaultStage;
    const selectExtension = (id: string) => {
        setExtensionIdInput(id);
        setStage('');
        setVersion('');
        setCompareVersion('');
        setResult(null);
        setError('');
    };
    const switchSource = (value: TestSource) => {
        setSource(value);
        setRequestId('');
        setAttemptIndex('');
        setRequestModel('');
        setChannelId('');
        setStage('');
        setResult(null);
        setError('');
    };

    const handleSelectHistoryLog = (value: string) => {
        setResult(null);
        setError('');
        const selected = recentLogs.find((item) => String(item.id) === value);
        if (!selected) return;
        setRequestId(String(selected.id));
        const attempts = selected.attempts ?? [];
        const lastAttempt = attempts.length > 0 ? attempts[attempts.length - 1] : undefined;
        setAttemptIndex(String(lastAttempt?.attempt_index ?? lastAttempt?.attempt_num ?? 0));
        const extId =
            lastAttempt?.extension_decision?.extension_id
            ?? [...attempts].reverse().find((attempt) => attempt.extension_decision?.extension_id)?.extension_decision?.extension_id;
        if (extId && extId !== extensionId) selectExtension(extId);
        if (selected.client_protocol && (DRY_RUN_PROTOCOLS as string[]).includes(selected.client_protocol)) {
            setProtocol(selected.client_protocol);
        }
        setRequestModel(selected.request_model_name || '');
        setChannelId(selected.channel > 0 ? String(selected.channel) : '');
    };

    const handleRun = () => {
        setResult(null);
        setError('');
        if (!extensionId.trim()) return setError(t('bindings.pickExtension'));
        if (!ext && !version.trim()) return setError(t('dryRun.needVersion'));
        if (fromLog && !/^[1-9]\d*$/.test(requestId)) return setError(t('dryRun.needLog'));
        if (fromLog && attemptIndex && !/^\d+$/.test(attemptIndex)) return setError(t('dryRun.badAttempt'));
        if (!fromLog) {
            try {
                const body = JSON.parse(bodyText);
                if (!body || typeof body !== 'object' || Array.isArray(body)) throw new Error();
            } catch { return setError(t('dryRun.badBody')); }
        }
        let quotaSnapshot: { chargedCalls: number; reservedCalls: number; maxCalls: number } | undefined;
        if (quotaSnapshotText.trim()) {
            try {
                quotaSnapshot = JSON.parse(quotaSnapshotText) as {
                    chargedCalls: number;
                    reservedCalls: number;
                    maxCalls: number;
                };
            } catch {
                setError(t('dryRun.invalidJson'));
                return;
            }
        }
        dryRunMutation.mutate(
            {
                extension_id: extensionId.trim(),
                version: version.trim() || undefined,
                compare_version: compareVersion.trim() || undefined,
                stage: selectedStage,
                protocol,
                request_id: fromLog ? Number(requestId) : undefined,
                attempt_index: fromLog && attemptIndex.trim() ? Number(attemptIndex) : undefined,
                request_model: requestModel.trim() || undefined,
                channel_id: channelId.trim() ? Number(channelId) : undefined,
                body: fromLog ? undefined : bodyText,
                quota_snapshot: quotaSnapshot,
            },
            {
                onSuccess: (data) => setResult(data),
                onError: (err) => {
                    if (err instanceof ApiError && err.status === 404 && fromLog) setError(t('dryRun.logMissing'));
                    else reportError(err);
                },
            },
        );
    };

    const action = result?.decision?.action;
    const reason = result?.decision?.reason;
    return (
        <div className="space-y-4">
            <fieldset disabled={dryRunMutation.isPending} className="min-w-0 space-y-4 rounded-3xl border border-border bg-card p-4 sm:p-6">
                <legend className="sr-only">{t('tabs.dryRun')}</legend>
                <p className="text-sm text-muted-foreground">{t('dryRun.hint')}</p>
                <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                    <ResourcePicker label={t('dryRun.extension')} value={extensionId} onChange={selectExtension}
                        options={extensions.map(({ extension }) => ({ id: extension.id, name: extension.name }))} />
                    <div className="min-w-0 space-y-2">
                        <Label className="text-sm">{t('dryRun.source')}</Label>
                        <Select value={source} onValueChange={(v) => switchSource(v as TestSource)}>
                            <SelectTrigger className="w-full" aria-label={t('dryRun.source')}><SelectValue /></SelectTrigger>
                            <SelectContent>
                                <SelectItem value="manual">{t('dryRun.manualBodyMode')}</SelectItem>
                                <SelectItem value="history">{t('dryRun.historyLogSelect')}</SelectItem>
                                <SelectItem value="id">{t('dryRun.byId')}</SelectItem>
                            </SelectContent>
                        </Select>
                    </div>
                    {source === 'history' && <div className="min-w-0 space-y-2 sm:col-span-2">
                        <Label className="text-sm">{t('dryRun.recent')}</Label>
                        <Select value={requestId} onValueChange={handleSelectHistoryLog}>
                            <SelectTrigger className="w-full" aria-label={t('dryRun.recent')}>
                                <SelectValue placeholder={t('dryRun.historyLogPlaceholder')} />
                            </SelectTrigger>
                            <SelectContent>
                                {recentLogs.map((l) => {
                                    const statusKey = l.state ?? (l.error ? 'failed' : 'success');
                                    const statusLabel = tLogStatus.has(statusKey) ? tLogStatus(statusKey) : statusKey;
                                    return (
                                        <SelectItem key={l.id} value={String(l.id)}>
                                            #{l.id} · {l.request_model_name} · {l.channel_name} ({statusLabel})
                                        </SelectItem>
                                    );
                                })}
                            </SelectContent>
                        </Select>
                        {!recentLogs.length && <p role="status" className="text-xs text-muted-foreground">
                            {t(recentLogsQuery.isLoading ? 'bindings.loading' : recentLogsQuery.isError ? 'bindings.loadFailed' : 'dryRun.noLogs')}
                        </p>}
                    </div>}
                    {source === 'id' && <div className="min-w-0 space-y-2">
                        <Label htmlFor="test-request-id" className="text-sm">{t('dryRun.requestId')}</Label>
                        <Input id="test-request-id" inputMode="numeric" value={requestId} onChange={(e) => {
                            setRequestId(e.target.value.trim()); setResult(null); setError('');
                        }} />
                    </div>}
                    <div className="min-w-0 space-y-2">
                        <Label className="text-sm">{t('dryRun.stage')}</Label>
                        <Select value={selectedStage} onValueChange={(v) => { setStage(v); setResult(null); }}>
                            <SelectTrigger className="w-full" aria-label={t('dryRun.stage')}><SelectValue /></SelectTrigger>
                            <SelectContent>
                                {stages.map((key) => <SelectItem key={key} value={key}>
                                    {t(`hookNames.${key}`)} · {key}
                                </SelectItem>)}
                            </SelectContent>
                        </Select>
                    </div>
                    {!fromLog && (
                        <div className="min-w-0 space-y-2">
                            <Label className="text-sm">{t('dryRun.protocol')}</Label>
                            <Select value={protocol} onValueChange={setProtocol}>
                                <SelectTrigger aria-label={t('dryRun.protocol')} className="w-full">
                                    <SelectValue />
                                </SelectTrigger>
                                <SelectContent>
                                    {DRY_RUN_PROTOCOLS.map((id) => (
                                        <SelectItem key={id} value={id}>{id}</SelectItem>
                                    ))}
                                </SelectContent>
                            </Select>
                        </div>
                    )}
                </div>
                {manualOnly && <p className="text-sm text-amber-700 dark:text-amber-300">{t('dryRun.manualOnly')}</p>}
                {!fromLog && (
                    <div className="min-w-0 space-y-2">
                        <Label htmlFor="test-body" className="text-sm">{t('dryRun.body')}</Label>
                        <textarea
                            id="test-body" rows={5}
                            value={bodyText}
                            onChange={(e) => { setBodyText(e.target.value); setResult(null); }}
                            className="w-full rounded-xl border border-input bg-background px-3 py-2 font-mono text-xs focus-visible:outline-2 focus-visible:outline-ring"
                        />
                    </div>
                )}
                <ExtensionSection inset expanded={!!extensionId && !ext} title={t('dryRun.advanced')} icon={SlidersHorizontal}>
                    <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
                        <div className="space-y-1">
                            <Label htmlFor="test-version" className="text-xs">{t('dryRun.version')}</Label>
                            <Input id="test-version"
                                value={version}
                                onChange={(e) => setVersion(e.target.value)}
                                className="h-9 rounded-xl font-mono text-xs"
                            />
                        </div>
                        <div className="space-y-1">
                            <Label htmlFor="test-compareVersion" className="text-xs">{t('dryRun.compareVersion')}</Label>
                            <Input id="test-compareVersion"
                                value={compareVersion}
                                onChange={(e) => setCompareVersion(e.target.value)}
                                className="h-9 rounded-xl font-mono text-xs"
                            />
                        </div>
                        {fromLog && (
                            <div className="space-y-1">
                                <Label htmlFor="test-attemptIndex" className="text-xs">{t('dryRun.attemptIndex')}</Label>
                                <Input id="test-attemptIndex"
                                    type="number"
                                    value={attemptIndex}
                                    onChange={(e) => setAttemptIndex(e.target.value)}
                                    className="h-9 rounded-xl font-mono text-xs"
                                />
                            </div>
                        )}
                        <div className="space-y-1">
                            <Label htmlFor="test-requestModel" className="text-xs">{t('dryRun.requestModel')}</Label>
                            <Input id="test-requestModel"
                                value={requestModel}
                                onChange={(e) => setRequestModel(e.target.value)}
                                className="h-9 rounded-xl font-mono text-xs"
                            />
                        </div>
                        <div className="space-y-1">
                            <Label htmlFor="test-channelId" className="text-xs">{t('dryRun.channelId')}</Label>
                            <Input id="test-channelId"
                                type="number"
                                value={channelId}
                                onChange={(e) => setChannelId(e.target.value)}
                                className="h-9 rounded-xl font-mono text-xs"
                            />
                        </div>
                        <div className="space-y-1 sm:col-span-2 lg:col-span-3">
                            <Label htmlFor="test-quotaSnapshot" className="text-xs">{t('dryRun.quotaSnapshot')}</Label>
                            <Input id="test-quotaSnapshot"
                                value={quotaSnapshotText}
                                onChange={(e) => setQuotaSnapshotText(e.target.value)}
                                placeholder='{"chargedCalls":12,"reservedCalls":0,"maxCalls":100}'
                                className="h-9 rounded-xl font-mono text-xs"
                            />
                        </div>
                    </div>
                </ExtensionSection>
                {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
                <div className="flex justify-end">
                    <Button
                        type="button"
                        disabled={dryRunMutation.isPending}
                        onClick={handleRun}
                    >
                        <Play className="size-3.5" />
                        {dryRunMutation.isPending ? t('dryRun.running') : t('dryRun.run')}
                    </Button>
                </div>
            </fieldset>

            {result && (
                <section className="space-y-3 rounded-3xl border border-border bg-card p-4 text-xs sm:p-6 motion-safe:animate-in motion-safe:fade-in motion-safe:duration-200">
                    <div className="flex flex-wrap items-center gap-2">
                        <h3 className="text-lg font-bold">{t('dryRun.result')}</h3>
                        <Badge variant="outline" className="font-mono text-[10px]">
                            {result.extension_id}@{result.version} · {result.stage}
                        </Badge>
                        <Badge variant="secondary" className="text-[10px]" title={result.quota_status}>
                            {t.has(`dryRun.quotaStatuses.${result.quota_status}`)
                                ? t(`dryRun.quotaStatuses.${result.quota_status}`)
                                : result.quota_status}
                        </Badge>
                        <span className="text-muted-foreground">{result.duration_ms}ms</span>
                    </div>
                    <div role="status" className="space-y-1 text-sm">
                        <p className="font-semibold">{result.error || result.patch_error ? t('dryRun.error') : action
                            ? (t.has(`decisionActions.${action}`) ? t(`decisionActions.${action}`) : action) : t('dryRun.noAction')}</p>
                        {reason && <p>{t.has(`reasons.${reason}`) ? t(`reasons.${reason}`) : reason}</p>}
                        {result.decision?.message && <p className="break-words">{result.decision.message}</p>}
                    </div>
                    {result.error && (
                        <div className="rounded-xl border border-destructive/40 bg-destructive/10 p-2 text-destructive">
                            {t('dryRun.error')}: {result.error}
                        </div>
                    )}
                    {result.patch_error && (
                        <div className="rounded-xl border border-destructive/40 bg-destructive/10 p-2 text-destructive">
                            {t('dryRun.patchError')}: {result.patch_error}
                        </div>
                    )}
                    {result.compare_field_diff && result.compare_field_diff.length > 0 && (
                        <div className="space-y-1">
                            <div className="font-semibold">{t('dryRun.compareDiff')}</div>
                            <pre className="scrollbar overflow-auto rounded-xl bg-muted p-2 font-mono text-[11px]">
                                {result.compare_field_diff.join('\n')}
                            </pre>
                        </div>
                    )}
                    <ExtensionSection inset title={t('dryRun.details')} icon={FileJson}>
                        <div className="grid grid-cols-1 gap-3 lg:grid-cols-2">
                            <div className="space-y-1">
                                <div className="font-semibold">{t('dryRun.session')}</div>
                                <pre className="scrollbar max-h-48 overflow-auto rounded-xl bg-muted p-2 font-mono text-[11px]">
                                    {JSON.stringify(result.session, null, 2)}
                                </pre>
                            </div>
                            <div className="space-y-1">
                                <div className="font-semibold">{t('dryRun.decision')}</div>
                                <pre className="scrollbar max-h-48 overflow-auto rounded-xl bg-muted p-2 font-mono text-[11px]">
                                    {JSON.stringify(result.decision ?? null, null, 2)}
                                </pre>
                            </div>
                            <div className="space-y-1 lg:col-span-2">
                                <div className="font-semibold">{t('dryRun.analysis')}</div>
                                <pre className="scrollbar max-h-60 overflow-auto rounded-xl bg-muted p-2 font-mono text-[11px]">
                                    {JSON.stringify(result.analysis, null, 2)}
                                </pre>
                            </div>
                            {result.patched_body && (
                                <div className="space-y-1 lg:col-span-2">
                                    <div className="font-semibold">{t('dryRun.patchedBody')}</div>
                                    <pre className="scrollbar max-h-60 overflow-auto rounded-xl bg-muted p-2 font-mono text-[11px]">
                                        {result.patched_body}
                                    </pre>
                                </div>
                            )}
                        </div>
                    </ExtensionSection>
                </section>
            )}
        </div>
    );
}

const DEFAULT_ROUTING_POLICY_YAML = `apiVersion: octopus.extension/v1
kind: RoutingPolicy
metadata:
  id: session-window-routing
  version: 1
  enabled: false
  priority: 100
match:
  channel_ids: []
  model_names: []
session:
  identity: auto
  minTurns: 15
  maxTurns: 100
  minUserMessages: 2
  requireToolCalls: true
decision:
  before_min: skip_candidate
  at_max: skip_candidate
  unknown: skip_candidate`;

function PoliciesPanel() {
    const t = useTranslations('extensions');
    const editLayoutId = useEditLayoutId();
    const reportError = useManagementError();
    const policiesQuery = useExtensionPolicies();
    const savePolicy = useSaveExtensionPolicy();
    const deletePolicy = useDeleteExtensionPolicy();
    const exportPolicies = useExportExtensionPolicies();
    const importPolicies = useImportExtensionPolicies();

    const [creating, setCreating] = useState(false);
    const [editing, setEditing] = useState<RoutingPolicyRecord | null>(null);
    const [policyText, setPolicyText] = useState(DEFAULT_ROUTING_POLICY_YAML);
    const [enabled, setEnabled] = useState(false);
    const [priority, setPriority] = useState('100');
    const [importText, setImportText] = useState('');
    const [importResult, setImportResult] = useState<RoutingPolicyImportResult | null>(null);

    const policies = policiesQuery.data ?? [];

    const resetEditor = () => {
        setCreating(false);
        setEditing(null);
        setPolicyText(DEFAULT_ROUTING_POLICY_YAML);
        setEnabled(false);
        setPriority('100');
    };

    const startEdit = (p: RoutingPolicyRecord) => {
        setEditing(p);
        setPolicyText(p.policy_yaml?.trim() ? p.policy_yaml : p.policy_json);
        setEnabled(p.enabled);
        setPriority(String(p.priority));
    };

    const handleSave = () => {
        const trimmed = policyText.trim();
        if (!trimmed) {
            toast.error(t('policies.emptyInput'));
            return;
        }
        const isJson = trimmed.startsWith('{');
        let parsedPolicy: Record<string, unknown> | undefined;
        if (isJson) {
            try {
                const parsed = JSON.parse(trimmed) as unknown;
                if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
                    throw new Error();
                }
                parsedPolicy = parsed as Record<string, unknown>;
            } catch {
                toast.error(t('policies.invalidJson'));
                return;
            }
        }
        const parsedPriority = Number.parseInt(priority, 10);
        savePolicy.mutate(
            {
                ...(isJson ? { policy: parsedPolicy } : { policy_yaml: trimmed }),
                enabled,
                priority: Number.isFinite(parsedPriority) ? parsedPriority : 100,
                expected_revision: editing?.revision,
            },
            {
                onSuccess: () => {
                    toast.success(t('policies.toast.saved'));
                    resetEditor();
                },
                onError: reportError,
            },
        );
    };

    const handleImport = () => {
        let parsed: RoutingPolicyExportPayload | Record<string, unknown>;
        try {
            const raw = JSON.parse(importText) as unknown;
            if (!raw || typeof raw !== 'object' || Array.isArray(raw)) throw new Error();
            parsed = raw as RoutingPolicyExportPayload;
        } catch {
            toast.error(t('policies.invalidJson'));
            return;
        }
        setImportResult(null);
        importPolicies.mutate(parsed, {
            onSuccess: (res) => {
                setImportResult(res);
                toast.success(t('policies.toast.imported'));
            },
            onError: reportError,
        });
    };

    return (
        <div className="space-y-4">
            <section className="@container/management rounded-3xl border border-border bg-card p-4">
                <Button className="mb-3" onClick={() => setCreating(true)}>
                    <Plus />{t('policies.createTitle')}
                </Button>
                {policiesQuery.isLoading ? <p role="status">{t('bindings.loading')}</p> : policiesQuery.isError ? (
                    <ListRequestError description={t('bindings.loadFailed')} retryLabel={t('refresh')} onRetry={policiesQuery.refetch} />
                ) : policies.length === 0 ? (
                    <p className="py-8 text-center text-xs text-muted-foreground">{t('policies.empty')}</p>
                ) : (
                    <Table className="management-table">
                        <TableHeader>
                            <TableRow>
                                <TableHead>{t('policies.id')}</TableHead>
                                <TableHead>{t('policies.version')}</TableHead>
                                <TableHead>{t('policies.priority')}</TableHead>
                                <TableHead>{t('bindings.status')}</TableHead>
                                <TableHead>{t('policies.updatedAt')}</TableHead>
                                <TableHead className="text-right">{t('bindings.actions')}</TableHead>
                            </TableRow>
                        </TableHeader>
                        <TableBody>
                            {policies.map((p) => (
                                <TableRow key={p.id}>
                                    <TableCell className="management-name font-mono text-xs">
                                        {p.id}
                                        {p.name && <div className="font-sans text-xs font-normal text-muted-foreground">{p.name}</div>}
                                    </TableCell>
                                    <TableCell className="font-mono text-xs" data-label={t('policies.version')}>v{p.version}</TableCell>
                                    <TableCell className="font-mono text-xs" data-label={t('policies.priority')}>{p.priority}</TableCell>
                                    <TableCell className="management-status text-xs">
                                        <Badge variant={p.enabled ? 'secondary' : 'outline'} className="text-[10px]">
                                            {t(p.enabled ? 'status.enabled' : 'status.disabled')}
                                        </Badge>
                                    </TableCell>
                                    <TableCell className="whitespace-nowrap text-xs text-muted-foreground" data-label={t('policies.updatedAt')}>
                                        {formatTimestamp(p.updated_at)}
                                    </TableCell>
                                    <TableCell className="management-actions text-right">
                                        <ExtensionEditButton layoutId={editLayoutId(p.id)} editing={editing?.id === p.id}
                                            onClick={() => startEdit(p)} />
                                        <ConfirmDelete name={p.id} pending={deletePolicy.isPending}
                                            onConfirm={() =>
                                                deletePolicy.mutate(
                                                    { id: p.id, expected_revision: p.revision },
                                                    {
                                                        onSuccess: () => {
                                                            toast.success(t('policies.toast.deleted'));
                                                        },
                                                        onError: reportError,
                                                    },
                                                )
                                            } />
                                    </TableCell>
                                </TableRow>
                            ))}
                        </TableBody>
                    </Table>
                )}
            </section>
            <ExtensionSection title={t('policies.importExportTitle')} icon={FileJson}>
                <div className="flex flex-wrap items-center justify-between gap-2">
                    <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        className="h-9 gap-1.5 rounded-xl text-xs"
                        disabled={exportPolicies.isPending}
                        onClick={() =>
                            exportPolicies.mutate(undefined, {
                                onSuccess: (data) => {
                                    const json = JSON.stringify(data, null, 2);
                                    setImportText(json);
                                    setImportResult(null);
                                    const url = URL.createObjectURL(new Blob([json], { type: 'application/json' }));
                                    const link = document.createElement('a');
                                    link.href = url;
                                    link.download = 'routing-policies.json';
                                    link.click();
                                    URL.revokeObjectURL(url);
                                },
                                onError: reportError,
                            })
                        }
                    >
                        <Download className="size-3.5" />
                        {t('policies.export')}
                    </Button>
                </div>
                <textarea
                    rows={4}
                    value={importText}
                    onChange={(e) => {
                        setImportText(e.target.value);
                        setImportResult(null);
                    }}
                    placeholder={t('policies.importPlaceholder')}
                    className="w-full rounded-xl border border-input bg-background px-3 py-2 font-mono text-xs"
                />
                <div className="flex justify-end">
                    <Button
                        type="button"
                        size="sm"
                        className="h-9 rounded-xl text-xs"
                        disabled={!importText.trim() || importPolicies.isPending}
                        onClick={handleImport}
                    >
                        {t('policies.import')}
                    </Button>
                </div>
                {importResult && (
                    <div role="status" className="text-xs text-muted-foreground">
                        {t('policies.importResult', {
                            created: importResult.created?.length ?? 0,
                            updated: importResult.updated?.length ?? 0,
                            errors: importResult.errors?.length ?? 0,
                        })}
                    </div>
                )}
            </ExtensionSection>
            <AnimatePresence>
                {(editing || creating) && (
                    <ExtensionEditorDialog
                        layoutId={editLayoutId(editing?.id)}
                        title={t(editing ? 'policies.editTitle' : 'policies.createTitle')}
                        subtitle={t('policies.subtitle')}
                        panelClassName="h-full w-full max-w-[760px]"
                        isPending={savePolicy.isPending}
                        submitLabel={t('policies.save')}
                        onSubmit={handleSave}
                        onClose={resetEditor}
                    >
                        <div className="flex flex-auto flex-col gap-4">
                            <div className="flex flex-wrap items-center gap-4 rounded-2xl border border-border/60 bg-muted/30 px-3 py-2.5">
                                <div className="flex items-center gap-2">
                                    <Switch id="policy-enabled" checked={enabled} onCheckedChange={setEnabled} />
                                    <Label htmlFor="policy-enabled" className="text-xs">{t('bindings.enable')}</Label>
                                </div>
                                <div className="flex items-center gap-1.5">
                                    <Label htmlFor="policy-priority" className="text-xs">{t('policies.priority')}</Label>
                                    <Input
                                        id="policy-priority"
                                        type="number"
                                        value={priority}
                                        onChange={(e) => setPriority(e.target.value)}
                                        className="h-8 w-20 rounded-xl font-mono text-xs"
                                    />
                                </div>
                            </div>
                            {creating && <p className="text-sm text-muted-foreground">{t('policies.templateHint')}</p>}
                            <div className="flex flex-1 flex-col gap-2">
                                <Label htmlFor="routing-policy-spec" className="text-xs">{t('policies.specLabel')}</Label>
                                <textarea
                                    id="routing-policy-spec"
                                    value={policyText}
                                    onChange={(e) => setPolicyText(e.target.value)}
                                    className="scrollbar min-h-28 w-full flex-1 resize-none rounded-xl border border-input bg-background px-3 py-2 font-mono text-xs focus-visible:outline-2 focus-visible:outline-ring"
                                />
                            </div>
                        </div>
                    </ExtensionEditorDialog>
                )}
            </AnimatePresence>
        </div>
    );
}

function MetricsSummarySection() {
    const t = useTranslations('extensions');
    const metricsQuery = useExtensionMetrics();
    const metrics = metricsQuery.data;
    if (metricsQuery.isError) return <ListRequestError description={t('bindings.loadFailed')}
        retryLabel={t('refresh')} onRetry={metricsQuery.refetch} />;
    if (!metrics) return <p role="status">{t('bindings.loading')}</p>;
    const hooks = metrics.hooks ?? metrics.hook_metrics ?? [];
    const routeEvaluations = metrics.route?.evaluations ?? metrics.route_evaluations ?? 0;
    const exhaustedRate = metrics.route?.exhausted_rate ?? metrics.exhausted_rate ?? 0;
    const quotaCharged = metrics.quota?.charged_calls ?? metrics.quota_charged_calls ?? 0;
    const quotaCompleted = metrics.quota?.completed_calls ?? metrics.quota_completed_calls ?? 0;
    const quotaFailed = metrics.quota?.failed_calls ?? metrics.quota_failed_calls ?? 0;
    const quotaDiscrepancy = metrics.quota?.upstream_discrepancy_count ?? metrics.quota_upstream_discrepancy_count ?? 0;

    return (
        <section className="space-y-3 rounded-3xl border border-border bg-card p-4 sm:p-5">
            <div className="space-y-0.5">
                <h3 className="text-lg font-bold text-card-foreground">{t('metrics.title')}</h3>
                <p className="text-xs text-muted-foreground">{t('metrics.subtitle')}</p>
            </div>
            <dl className="grid grid-cols-2 gap-3 text-xs sm:grid-cols-3 lg:grid-cols-6">
                <div className="rounded-2xl border border-border/70 bg-muted/30 p-3">
                    <dt className="text-muted-foreground">{t('metrics.routeEvaluations')}</dt>
                    <dd className="mt-1 font-mono text-base font-semibold">{routeEvaluations}</dd>
                </div>
                <div className="rounded-2xl border border-border/70 bg-muted/30 p-3">
                    <dt className="text-muted-foreground">{t('metrics.exhaustedRate')}</dt>
                    <dd className="mt-1 font-mono text-base font-semibold">
                        {(exhaustedRate * 100).toFixed(1)}%
                    </dd>
                </div>
                <div className="rounded-2xl border border-border/70 bg-muted/30 p-3">
                    <dt className="text-muted-foreground">{t('metrics.quotaCharged')}</dt>
                    <dd className="mt-1 font-mono text-base font-semibold">{quotaCharged}</dd>
                </div>
                <div className="rounded-2xl border border-border/70 bg-muted/30 p-3">
                    <dt className="text-muted-foreground">{t('metrics.quotaCompleted')}</dt>
                    <dd className="mt-1 font-mono text-base font-semibold">{quotaCompleted}</dd>
                </div>
                <div className="rounded-2xl border border-border/70 bg-muted/30 p-3">
                    <dt className="text-muted-foreground">{t('metrics.quotaFailed')}</dt>
                    <dd className="mt-1 font-mono text-base font-semibold">{quotaFailed}</dd>
                </div>
                <div className="rounded-2xl border border-border/70 bg-muted/30 p-3">
                    <dt className="text-muted-foreground">{t('metrics.quotaDiscrepancy')}</dt>
                    <dd className="mt-1 font-mono text-base font-semibold">{quotaDiscrepancy}</dd>
                </div>
            </dl>
            {hooks.length > 0 && (
                <Table>
                    <TableHeader>
                        <TableRow>
                            <TableHead>{t('audits.extension')}</TableHead>
                            <TableHead>{t('audits.hook')}</TableHead>
                            <TableHead>{t('metrics.calls')}</TableHead>
                            <TableHead>{t('metrics.errorRate')}</TableHead>
                            <TableHead>P50 / P95 / P99</TableHead>
                        </TableRow>
                    </TableHeader>
                    <TableBody>
                        {hooks.map((h) => (
                            <TableRow key={`${h.extension_id}:${h.hook}`}>
                                <TableCell className="font-mono text-xs">{h.extension_id}</TableCell>
                                <TableCell className="font-mono text-xs">{h.hook}</TableCell>
                                <TableCell className="font-mono text-xs">{h.total_calls}</TableCell>
                                <TableCell className="font-mono text-xs">{(h.error_rate * 100).toFixed(1)}%</TableCell>
                                <TableCell className="font-mono text-xs">
                                    {h.duration_ms_p50.toFixed(1)} / {h.duration_ms_p95.toFixed(1)} / {h.duration_ms_p99.toFixed(1)} ms
                                </TableCell>
                            </TableRow>
                        ))}
                    </TableBody>
                </Table>
            )}
        </section>
    );
}

function ProviderRow({ provider: p }: { provider: ExtensionProviderInfo }) {
    const t = useTranslations('extensions.providers');
    const reportError = useManagementError();
    const selectProvider = useSelectExtensionProvider();
    return <TableRow>
        <TableCell className="font-mono text-xs">{p.point}</TableCell>
        <TableCell className="font-mono text-xs text-muted-foreground">{p.default_provider}</TableCell>
        <TableCell className="space-y-1 text-xs">
            <Badge variant={p.conflict ? 'destructive' : 'outline'} className="text-[10px]">
                {p.conflict ? t('conflict') : p.disabled ? t('disabled') : p.scoped ? t('scopedActive') : p.overridden
                    ? `${p.active_extension_id}@${p.active_extension_version}` : t('builtinActive')}
            </Badge>
            {p.candidates.map((candidate) => <div key={candidate.extension_id} className="font-mono text-[10px] text-muted-foreground">
                {candidate.extension_id}@{candidate.version} · {candidate.scope} · {candidate.operation}
                {candidate.active && ` · ${t('scopeActive')}`}
                {!candidate.available && ` · ${t('unavailable')}`}
            </div>)}
        </TableCell>
        <TableCell>
            <Select value={p.selected_extension_id || '__automatic'} disabled={selectProvider.isPending}
                onValueChange={(value) => selectProvider.mutate({ point: p.point,
                    extension_id: value === '__automatic' ? '' : value, expected_revision: p.revision }, { onError: reportError })}>
                <SelectTrigger className="h-9 min-w-36 rounded-xl text-xs" aria-label={t('selectionFor', { point: p.point })}>
                    <SelectValue />
                </SelectTrigger>
                <SelectContent>
                    <SelectItem value="__automatic">{t('automatic')}</SelectItem>
                    <SelectItem value={p.default_provider}>{t('builtinActive')}</SelectItem>
                    {p.selected_extension_id && p.selected_extension_id !== p.default_provider &&
                        !p.candidates.some((candidate) => candidate.extension_id === p.selected_extension_id) &&
                        <SelectItem value={p.selected_extension_id}>{p.selected_extension_id} · {t('unavailable')}</SelectItem>}
                    {p.candidates.map((candidate) => <SelectItem key={candidate.extension_id} value={candidate.extension_id}>
                        {candidate.extension_id}@{candidate.version}
                    </SelectItem>)}
                </SelectContent>
            </Select>
        </TableCell>
    </TableRow>;
}

export function Extensions() {
    const t = useTranslations('extensions');
    const queryClient = useQueryClient();
    const reduceMotion = useReducedMotion();
    const tabListRef = useRef<HTMLDivElement>(null);

    const listQuery = useExtensionList();
    const providersQuery = useExtensionProviders();
    const uiManifestQuery = useAdminUIManifest(!isSafeUIMode());
    const auditsQuery = useExtensionAudits();
    const quotasQuery = useExtensionQuotas();
    const [activeTab, setActiveTab] = useState(() => (useDryRunIntentStore.getState().intent ? 'dryrun' : 'installed'));
    const scanQuery = useScanExtensions(activeTab === 'discover');
    const dryRunIntent = useDryRunIntentStore((s) => s.intent);
    const [handledIntent, setHandledIntent] = useState<DryRunIntent | null>(() => dryRunIntent);

    if (dryRunIntent && dryRunIntent !== handledIntent) {
        setHandledIntent(dryRunIntent);
        setActiveTab('dryrun');
    }

    // 通过卡片快捷操作切换时，也只滚动页签栏，不移动整个页面。
    useEffect(() => {
        const list = tabListRef.current;
        const tab = list?.querySelector<HTMLElement>('[role="tab"][aria-selected="true"]');
        if (!list || !tab || list.scrollWidth <= list.clientWidth) return;

        const bounds = list.getBoundingClientRect();
        const item = tab.getBoundingClientRect();
        const margin = Math.min(item.width, bounds.width / 4);
        if (item.left - bounds.left >= margin && bounds.right - item.right >= margin) return;
        list.scrollBy({
            left: item.left - bounds.left + (item.width - bounds.width) / 2,
            behavior: reduceMotion || tab.matches(':focus-visible') ? 'instant' : 'smooth',
        });
    }, [activeTab, reduceMotion]);

    const items = listQuery.data?.items ?? [];
    const providers = providersQuery.data ?? [];
    const unavailableUI = uiManifestQuery.data?.unavailable ?? [];
    const scanned = scanQuery.isError ? undefined : scanQuery.data;
    const installedById = new Map(items.map(({ extension }) => [extension.id, extension]));
    const available = scanned?.packages.filter((pkg) => {
        const installed = installedById.get(pkg.id);
        // 同版本文件有变化时仍需显示冲突，不能当作新版本安装。
        return !installed || installed.version !== pkg.version || installed.content_digest !== pkg.content_digest;
    }) ?? [];
    const inspectorActive = useSyncExternalStore(extensionRegistry.subscribeUI, extensionRegistry.isInspectorActive);
    const targetWarnings = useSyncExternalStore(extensionRegistry.subscribeUI, extensionRegistry.getTargetWarnings);
    const [testTarget, setTestTarget] = useState<{ id: string; sequence: number }>();
    const [recordView, setRecordView] = useState('audits');
    const [toolsOpen, setToolsOpen] = useState(false);
    const [bindingDraft, setBindingDraft] = useState<BindingDraft | null>(null);
    const hasConflict = providers.some((p) => p.conflict);
    const tabListClassName = 'max-w-full justify-start overflow-x-auto bg-foreground/6 pointer-fine:scrollbar **:data-[state=inactive]:text-foreground/80';

    return (
        <PageContent
            isLoading={listQuery.isLoading}
            className="flex flex-1 flex-col gap-4 pb-nav-clearance md:pb-[calc(1rem+var(--safe-area-bottom))]"
        >
            <Tabs value={activeTab} onValueChange={setActiveTab} className="min-w-0 flex-1 gap-4">
                <div className="flex min-w-0 flex-col-reverse gap-3 lg:flex-row lg:items-center lg:justify-between">
                    <TabsList ref={tabListRef} aria-label={t('title')}
                        className={cn(tabListClassName, 'min-w-0 max-sm:w-full')}>
                        <TabsTrigger value="installed">{t('tabs.installed')}</TabsTrigger>
                        <TabsTrigger value="discover">{t('tabs.discover')}</TabsTrigger>
                        <TabsTrigger value="bindings">{t('tabs.bindings')}</TabsTrigger>
                        <TabsTrigger value="policies">{t('tabs.policies')}</TabsTrigger>
                        <TabsTrigger value="dryrun">{t('tabs.dryRun')}</TabsTrigger>
                        <TabsTrigger value="records">{t('records')}</TabsTrigger>
                    </TabsList>
                    <div className="flex shrink-0 flex-wrap items-center justify-end gap-1 max-lg:min-h-9">
                        {activeTab !== 'discover' && (
                            <Button variant="ghost" size="icon" className="text-muted-foreground hover:bg-primary/10 hover:text-foreground"
                                title={t('refresh')} aria-label={t('refresh')}
                                onClick={() => void queryClient.invalidateQueries({ queryKey: extensionQueryKeys.all })}>
                                <RefreshCw aria-hidden="true" />
                            </Button>
                        )}
                        <Popover open={toolsOpen} onOpenChange={setToolsOpen}>
                            <PopoverTrigger asChild>
                                <Button variant={inspectorActive ? 'secondary' : 'ghost'} size="sm"
                                    className="text-muted-foreground hover:bg-primary/10 hover:text-foreground data-[state=open]:bg-muted data-[state=open]:text-foreground">
                                    {inspectorActive ? <Crosshair /> : <MoreHorizontal />}
                                    {t(inspectorActive ? 'inspectorActive' : 'tools')}
                                </Button>
                            </PopoverTrigger>
                            <PopoverContent align="end" className="flex w-56 flex-col gap-1 p-1.5 shadow-xl">
                                <Button variant={inspectorActive ? 'secondary' : 'ghost'} className="justify-start"
                                    onClick={() => {
                                        setToolsOpen(false);
                                        extensionRegistry.setInspectorActive(!inspectorActive);
                                    }}>
                                    <Crosshair />{t(inspectorActive ? 'inspectorActive' : 'inspectorToggle')}
                                </Button>
                                <Button variant="ghost" className="justify-start" onClick={enterSafeUIMode}>
                                    <RotateCcw />{t('safeModeButton')}
                                </Button>
                            </PopoverContent>
                        </Popover>
                    </div>
                </div>

                <TabsContents autoHeight>
                    <TabsContent value="installed" className="space-y-4">
                        {unavailableUI.length > 0 && (
                            <div role="alert" className="space-y-1 rounded-2xl border border-destructive/40 bg-destructive/10 p-3 text-xs text-destructive">
                                <div className="font-semibold">{t('unavailableUiBanner')}</div>
                                {unavailableUI.map((u) => (
                                    <div key={`${u.id}-${u.version}`} className="font-mono">
                                        {u.id}@{u.version}: {u.reason}
                                    </div>
                                ))}
                            </div>
                        )}
                        {targetWarnings.length > 0 && (
                            <div role="status" className="space-y-1 rounded-2xl border border-amber-500/40 bg-amber-500/10 p-3 text-xs">
                                <div className="font-semibold">{t('targetMigrationTitle')}</div>
                                {targetWarnings.map((w) => (
                                    <div key={`${w.extensionId}:${w.deprecatedId}`} className="font-mono">
                                        {t('targetMigrationItem', {
                                            extensionId: w.extensionId,
                                            deprecatedId: w.deprecatedId,
                                            replacement: w.replacement,
                                            sinceVersion: w.sinceVersion,
                                        })}
                                    </div>
                                ))}
                            </div>
                        )}
                        {hasConflict && <p role="alert" className="text-sm text-destructive">{t('providers.conflict')}</p>}
                        {listQuery.isError ? (
                            <ListRequestError description={t('loadError')} retryLabel={t('refresh')} onRetry={listQuery.refetch} />
                        ) : items.length === 0 ? (
                            <div className="flex flex-col items-center gap-3 px-5 py-10 text-center">
                                <Puzzle className="size-10 text-muted-foreground opacity-40" aria-hidden="true" />
                                <h3 className="font-semibold">{t('installed.empty')}</h3>
                                <Button variant="outline" size="sm" onClick={() => setActiveTab('discover')}>
                                    {t('discover.browse')}<ChevronRight aria-hidden="true" />
                                </Button>
                            </div>
                        ) : (
                            <div className="grid grid-cols-1 gap-4 md:grid-cols-2 lg:grid-cols-3">
                                {items.map((item) => (
                                    <InstalledExtensionCard key={`${item.extension.id}-${item.extension.revision}`} item={item} onBind={() => {
                                        setBindingDraft({ extensionId: item.extension.id });
                                        setActiveTab('bindings');
                                    }} onTest={() => {
                                        setTestTarget((prev) => ({ id: item.extension.id, sequence: (prev?.sequence ?? 0) + 1 }));
                                        setActiveTab('dryrun');
                                    }} />
                                ))}
                            </div>
                        )}
                        {providers.length > 0 && (
                            <ExtensionSection expanded={hasConflict} title={t('providers.title')} icon={Layers}>
                                <p className="text-xs text-muted-foreground">{t('providers.subtitle')}</p>
                                <Table>
                                    <TableHeader>
                                        <TableRow>
                                            <TableHead>{t('providers.point')}</TableHead>
                                            <TableHead>{t('providers.default')}</TableHead>
                                            <TableHead>{t('providers.active')}</TableHead>
                                            <TableHead>{t('providers.selection')}</TableHead>
                                        </TableRow>
                                    </TableHeader>
                                    <TableBody>
                                        {providers.map((p) => <ProviderRow key={p.point} provider={p} />)}
                                    </TableBody>
                                </Table>
                            </ExtensionSection>
                        )}
                    </TabsContent>

                    <TabsContent value="discover" className="space-y-4">
                        <div className="flex items-center justify-between gap-3">
                            <p className="text-sm text-muted-foreground">{t('discover.hint')}</p>
                            <Button variant="outline" size="sm" className="shrink-0" disabled={scanQuery.isFetching}
                                onClick={() => void scanQuery.refetch()}>
                                <RefreshCw aria-hidden="true" className={scanQuery.isFetching ? 'motion-safe:animate-spin' : undefined} />
                                {t(scanQuery.isFetching ? 'discover.scanning' : 'discover.scan')}
                            </Button>
                        </div>
                        {scanned?.warnings && scanned.warnings.length > 0 && (
                            <div className="space-y-1 rounded-2xl border border-amber-500/40 bg-amber-500/10 p-3 text-xs [overflow-wrap:anywhere]">
                                <div className="font-semibold">{t('discover.warnings')}</div>
                                {scanned.warnings.map((w, idx) => (
                                    <div key={idx} className="font-mono">{w}</div>
                                ))}
                            </div>
                        )}
                        {listQuery.isError ? (
                            <ListRequestError description={t('loadError')} retryLabel={t('refresh')} onRetry={listQuery.refetch} />
                        ) : scanQuery.isError && !scanQuery.isFetching ? (
                            <p role="alert" className="px-4 py-10 text-center text-sm text-destructive">{t('discover.failed')}</p>
                        ) : !available.length ? (
                            <div role="status" className="px-4 py-10 text-center text-sm text-muted-foreground">
                                {t(scanQuery.isFetching ? 'discover.scanning'
                                    : scanned?.packages.length ? 'discover.allInstalled' : 'discover.none')}
                            </div>
                        ) : (
                            <div className="grid grid-cols-1 gap-4 md:grid-cols-2" aria-busy={scanQuery.isFetching} inert={scanQuery.isFetching}>
                                {available.map((pkg) => {
                                    const installed = installedById.get(pkg.id);
                                    return <DiscoveredPackageCard
                                        key={`${pkg.id}-${pkg.version}-${pkg.content_digest}-${installed?.revision ?? 0}`}
                                        pkg={pkg} installed={installed} onInstalled={() => setActiveTab('installed')}
                                    />;
                                })}
                            </div>
                        )}
                    </TabsContent>

                    <TabsContent value="bindings" className="space-y-4">
                        <BindingsPanel extensions={items} draft={bindingDraft} setDraft={setBindingDraft} />
                    </TabsContent>

                    <TabsContent value="policies">
                        <PoliciesPanel />
                    </TabsContent>

                    <TabsContent value="dryrun">
                        <DryRunPanel key={testTarget?.sequence} extensions={items} initialId={testTarget?.id} active={activeTab === 'dryrun'} />
                    </TabsContent>

                    <TabsContent value="records">
                        <Tabs value={recordView} onValueChange={setRecordView} className="gap-4">
                            <TabsList aria-label={t('records')} className={tabListClassName}>
                                {(['audits', 'quotas', 'metrics'] as const).map((view) => (
                                    <TabsTrigger key={view} value={view}>{t(`tabs.${view}`)}</TabsTrigger>
                                ))}
                            </TabsList>
                            <TabsContents>
                                <TabsContent value="audits" className="rounded-3xl border border-border bg-card p-4">
                                    {auditsQuery.isLoading ? <p role="status">{t('bindings.loading')}</p> : auditsQuery.isError ? (
                                        <ListRequestError description={t('bindings.loadFailed')} retryLabel={t('refresh')} onRetry={auditsQuery.refetch} />
                                    ) : (auditsQuery.data ?? []).length === 0 ? (
                                        <p className="py-8 text-center text-xs text-muted-foreground">{t('audits.empty')}</p>
                                    ) : (
                                        <Table>
                                            <TableHeader>
                                                <TableRow>
                                                    <TableHead>{t('audits.time')}</TableHead>
                                                    <TableHead>{t('audits.request')}</TableHead>
                                                    <TableHead>{t('audits.extension')}</TableHead>
                                                    <TableHead>{t('audits.hook')}</TableHead>
                                                    <TableHead>{t('audits.decision')}</TableHead>
                                                    <TableHead>{t('audits.reason')}</TableHead>
                                                    <TableHead className="text-right">{t('audits.duration')}</TableHead>
                                                </TableRow>
                                            </TableHeader>
                                            <TableBody>
                                                {(auditsQuery.data ?? []).map((a) => (
                                                    <TableRow key={a.id}>
                                                        <TableCell className="whitespace-nowrap text-xs text-muted-foreground">
                                                            {formatTimestamp(a.created_at)}
                                                        </TableCell>
                                                        <TableCell className="font-mono text-xs">{a.request_id}</TableCell>
                                                        <TableCell className="font-mono text-xs">
                                                            {a.extension_id}@{a.extension_version}
                                                        </TableCell>
                                                        <TableCell className="font-mono text-xs">{t.has(`hookNames.${a.hook}`) ? t(`hookNames.${a.hook}`) : a.hook}</TableCell>
                                                        <TableCell className="text-xs">
                                                            <Badge variant={a.decision === 'allow' || a.decision === 'pass' ? 'secondary' : 'outline'} className="gap-1 text-[10px]" title={a.decision}>
                                                                {(a.decision === 'allow' || a.decision === 'pass') && <CheckCircle2 className="size-3" />}
                                                                {t.has(`decisionActions.${a.decision}`) ? t(`decisionActions.${a.decision}`) : a.decision}
                                                            </Badge>
                                                        </TableCell>
                                                        <TableCell className="text-xs" title={a.reason || ''}>
                                                            {a.reason
                                                                ? (t.has(`reasons.${a.reason}`) ? t(`reasons.${a.reason}`) : a.reason)
                                                                : '—'}
                                                        </TableCell>
                                                        <TableCell className="text-right font-mono text-xs">{a.duration_ms}ms</TableCell>
                                                    </TableRow>
                                                ))}
                                            </TableBody>
                                        </Table>
                                    )}
                                </TabsContent>
                                <TabsContent value="quotas" className="rounded-3xl border border-border bg-card p-4">
                                    {quotasQuery.isLoading ? <p role="status">{t('bindings.loading')}</p> : quotasQuery.isError ? (
                                        <ListRequestError description={t('bindings.loadFailed')} retryLabel={t('refresh')} onRetry={quotasQuery.refetch} />
                                    ) : (quotasQuery.data ?? []).length === 0 ? (
                                        <p className="py-8 text-center text-xs text-muted-foreground">{t('quotas.empty')}</p>
                                    ) : (
                                        <Table>
                                            <TableHeader>
                                                <TableRow>
                                                    <TableHead>{t('quotas.extension')}</TableHead>
                                                    <TableHead>{t('quotas.scope')}</TableHead>
                                                    <TableHead>{t('quotas.session')}</TableHead>
                                                    <TableHead>{t('quotas.charged')}</TableHead>
                                                    <TableHead>{t('quotas.reserved')}</TableHead>
                                                    <TableHead>{t('quotas.completed')}</TableHead>
                                                    <TableHead>{t('quotas.status')}</TableHead>
                                                </TableRow>
                                            </TableHeader>
                                            <TableBody>
                                                {(quotasQuery.data ?? []).map((q) => (
                                                    <TableRow key={q.id}>
                                                        <TableCell className="font-mono text-xs">{q.extension_id}</TableCell>
                                                        <TableCell className="font-mono text-xs">{q.quota_scope_id}</TableCell>
                                                        <TableCell className="font-mono text-xs">{q.session_ref}</TableCell>
                                                        <TableCell className="font-mono text-xs">{q.charged_calls}</TableCell>
                                                        <TableCell className="font-mono text-xs">{q.reserved_calls}</TableCell>
                                                        <TableCell className="font-mono text-xs">{q.completed_calls}</TableCell>
                                                        <TableCell className="text-xs">
                                                            <Badge variant="outline" className="text-[10px]">{q.status === 'active' ? t('quotas.active') : q.status}</Badge>
                                                        </TableCell>
                                                    </TableRow>
                                                ))}
                                            </TableBody>
                                        </Table>
                                    )}
                                </TabsContent>
                                <TabsContent value="metrics">
                                    {recordView === 'metrics' && <MetricsSummarySection />}
                                </TabsContent>
                            </TabsContents>
                        </Tabs>
                    </TabsContent>
                </TabsContents>
            </Tabs>
        </PageContent>
    );
}
