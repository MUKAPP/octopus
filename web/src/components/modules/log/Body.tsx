import { useCallback, useEffect, useId, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { AnimatePresence, MotionConfig, motion, useReducedMotion, type Transition } from 'motion/react';
import { AlertTriangle, Braces, Check, ChevronDown, Copy, Download, ExternalLink, FileText, Info, Loader2, X } from 'lucide-react';
import JsonView from '@uiw/react-json-view';
import { githubDarkTheme } from '@uiw/react-json-view/githubDark';
import { githubLightTheme } from '@uiw/react-json-view/githubLight';
import { useLocale, useTranslations } from 'use-intl';
import type { LogContentOmission, LogContentPreview, LogResponseImage } from '@/api/endpoints/log';
import { fetchLogImage } from '@/api/endpoints/log';
import { useTheme } from '@/provider/theme-context';
import { MorphingDialogOverlayLayer } from '@/components/ui/morphing-dialog';
import { useMorphingDialog } from '@/components/ui/morphing-dialog-context';
import { toast } from '@/components/common/Toast';
import { cn } from '@/lib/utils';
import { copyText } from '@/lib/clipboard';
import { EASING, REDUCED_MOTION_TRANSITION, SPRING } from '@/lib/animations/fluid-transitions';
import { formatBytes } from './format';

/** 树视图默认展开到该层级，更深的节点折叠并可逐个展开。 */
const initialExpandLevel = 2;

/** 仅限制页面文本渲染；复制和下载始终使用完整的已保存正文。 */
const textPreviewMaxChars = 20_000;

function formatCount(value: number, locale: string): string {
    if (!Number.isFinite(value)) return '—';
    return new Intl.NumberFormat(locale).format(value);
}

/** 依 JSON Pointer 规则拼接键路径；根为 ""。 */
function pointerFromKeys(keys: readonly (string | number)[] | undefined): string {
    if (!keys || keys.length === 0) return '';
    return `/${keys.map((key) => String(key).replace(/~/g, '~0').replace(/\//g, '~1')).join('/')}`;
}

const OMISSION_KIND_KEYS = {
    string: 'kindString',
    array: 'kindArray',
    object: 'kindObject',
    binary: 'kindBinary',
} as const;

/**
 * 部分响应提示：默认只展示简短说明，大小、原因和省略字段通过详情展开。
 * 缺少保存元数据的旧记录返回 null，由正文面板沿用原有的截断徽标。
 */
function LogLossNotice({ preview, truncated }: { preview?: LogContentPreview; truncated?: boolean }) {
    const t = useTranslations('log.card');
    const locale = useLocale();
    if (preview === undefined) return null;

    const omissions = preview.omissions ?? [];
    const omittedDetails = preview.omitted_details ?? 0;
    const isLossy = truncated === true
        || preview.reason !== undefined
        || omissions.length > 0
        || omittedDetails > 0
        || preview.original_bytes !== preview.stored_bytes;
    if (!isLossy) return null;

    const reason = preview.reason === 'size_limit'
        ? t('reasonSizeLimit')
        : preview.reason === 'invalid_utf8'
            ? t('reasonInvalidUtf8')
            : undefined;

    return (
        <div className="flex flex-col gap-1.5 border-b border-border/70 bg-amber-500/5 px-3 py-2.5 text-xs md:px-4">
            <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
                <AlertTriangle className="size-3.5 shrink-0 text-amber-600 dark:text-amber-400" aria-hidden="true" />
                <span className="font-medium text-amber-700 dark:text-amber-300">{t('lossyPreview')}</span>
            </div>
            <p className="min-w-0 break-words text-muted-foreground">{t('partialContentHint')}</p>
            <details className="min-w-0 text-muted-foreground">
                <summary className="cursor-pointer rounded-sm hover:text-foreground focus-visible:outline-2 focus-visible:outline-ring">{t('previewDetails')}</summary>
                <p className="mt-1.5 min-w-0 break-words tabular-nums text-muted-foreground">
                    {t('originalSize')} {formatBytes(preview.original_bytes, locale)}
                    {' · '}
                    {t('storedSize')} {formatBytes(preview.stored_bytes, locale)}
                    {reason && <>{' · '}{reason}</>}
                </p>
                {(omissions.length > 0 || omittedDetails > 0) && (
                    <div className="mt-1.5 flex flex-col gap-1">
                        <span className="text-muted-foreground">{t('omittedFields')}</span>
                        {omissions.length > 0 && (
                            <ul className="scrollbar flex max-h-32 flex-col gap-1 overflow-y-auto overscroll-contain pr-1">
                                {omissions.map((omission) => (
                                    <li
                                        key={`${omission.path}-${omission.kind}`}
                                        className="flex min-w-0 flex-wrap items-baseline gap-x-1.5 gap-y-0.5"
                                    >
                                        <code className="min-w-0 break-all rounded bg-muted px-1 py-0.5 font-mono text-[11px] text-foreground">
                                            {omission.path === '' ? t('rootPath') : omission.path}
                                        </code>
                                        <span className="shrink-0 text-muted-foreground">{t(OMISSION_KIND_KEYS[omission.kind])}</span>
                                        <span className="min-w-0 break-words tabular-nums text-muted-foreground">
                                            {omission.original_items !== undefined || omission.stored_items !== undefined
                                                ? `${formatCount(omission.original_items ?? 0, locale)} → ${formatCount(omission.stored_items ?? 0, locale)} ${t('itemsUnit')}`
                                                : `${formatBytes(omission.original_bytes ?? 0, locale)} → ${formatBytes(omission.stored_bytes ?? 0, locale)}`}
                                        </span>
                                    </li>
                                ))}
                            </ul>
                        )}
                        {omittedDetails > 0 && (
                            <span className="text-muted-foreground">{t('omittedDetailsMore', { count: omittedDetails })}</span>
                        )}
                    </div>
                )}
            </details>
        </div>
    );
}

type BodyView = 'tree' | 'text';

const imageFileExtensions: Record<string, string> = { 'image/png': 'png', 'image/jpeg': 'jpg', 'image/webp': 'webp', 'image/gif': 'gif', 'image/avif': 'avif', 'image/svg+xml': 'svg',
};

const imageViewerSpring = SPRING.morph;

/** 单张生成图片：独立放大与保存原图，关闭图片不会关闭日志详情。 */
function GeneratedImage({ src, number }: { src: string; number: number }) {
    const t = useTranslations('log.card');
    const [failedSrc, setFailedSrc] = useState<string | null>(null);
    const [viewerOpen, setViewerOpen] = useState(false);
    const [saving, setSaving] = useState(false);
    const [instantMotion, setInstantMotion] = useState(false);
    const [shouldReduceMotion, setShouldReduceMotion] = useState(() =>
        window.matchMedia('(prefers-reduced-motion: reduce)').matches
    );
    const viewerId = useId();
    const failed = failedSrc === src;
    const disableMorph = shouldReduceMotion || instantMotion;
    // 保持缩略图身份稳定；即时路径使用独立目标，避免共享投影的首帧闪跳。
    const viewerLayoutId = disableMorph ? `${viewerId}-static` : viewerId;
    const viewerTransition: Transition = disableMorph ? { duration: 0 } : imageViewerSpring;
    const backdropTransition: Transition = instantMotion
        ? { duration: 0 }
        : shouldReduceMotion ? REDUCED_MOTION_TRANSITION : { duration: 0.2, ease: EASING.easeOutExpo };
    const closeViewer = useCallback((instant = false) => {
        setInstantMotion((current) => current || instant);
        setViewerOpen(false);
    }, []);

    useEffect(() => {
        const mediaQuery = window.matchMedia('(prefers-reduced-motion: reduce)');
        const handleChange = (event: MediaQueryListEvent) => {
            setShouldReduceMotion(event.matches);
        };
        mediaQuery.addEventListener('change', handleChange);
        return () => mediaQuery.removeEventListener('change', handleChange);
    }, []);

    const handleSave = async () => {
        setSaving(true);
        try {
            const blob = await fetchLogImage(src);
            const extension = imageFileExtensions[blob.type];
            const url = URL.createObjectURL(blob);
            const anchor = document.createElement('a');
            try {
                anchor.href = url;
                anchor.download = `octopus-image-${number}${extension ? `.${extension}` : ''}`;
                document.body.appendChild(anchor);
                anchor.click();
            } finally {
                anchor.remove();
                URL.revokeObjectURL(url);
            }
        } catch {
            toast.error(t('imageSaveFailed'), { description: t('imageSaveFailedHint') });
        } finally {
            setSaving(false);
        }
    };

    const imageActions = (
        <div className="flex min-w-0 flex-wrap items-center justify-end gap-2">
            <a
                href={src}
                target="_blank"
                rel="noopener noreferrer"
                referrerPolicy="no-referrer"
                className="flex min-h-11 touch-manipulation select-none items-center justify-center gap-1.5 rounded-xl bg-muted px-4 text-sm font-medium text-muted-foreground transition-[background-color,color,transform] duration-150 hover:bg-muted/80 hover:text-foreground focus-visible:outline-2 focus-visible:outline-ring active:scale-[0.98] motion-reduce:transform-none"
            >
                <ExternalLink className="size-4" aria-hidden="true" />
                {t('openOriginalImage')}
            </a>
            <button
                type="button"
                onClick={() => void handleSave()}
                disabled={saving || failed}
                aria-busy={saving}
                className="flex min-h-11 touch-manipulation select-none items-center justify-center gap-1.5 rounded-xl bg-primary px-4 text-sm font-medium text-primary-foreground transition-[background-color,transform] duration-150 hover:bg-primary/90 focus-visible:outline-2 focus-visible:outline-ring active:scale-[0.98] motion-reduce:transform-none disabled:pointer-events-none disabled:opacity-50"
            >
                {saving ? <Loader2 className="size-4 animate-spin motion-reduce:animate-none" aria-hidden="true" /> : <Download className="size-4" aria-hidden="true" />}
                {t('saveImage')}
            </button>
        </div>
    );

    const imageView = (
        <div className="flex min-w-0 flex-col gap-2">
            {failed ? (
                <p className="px-3 py-6 text-center text-xs text-destructive">{t('imageLoadFailed')}</p>
            ) : (
                <motion.button
                    type="button"
                    layoutId={viewerId}
                    layoutDependency={false}
                    transition={viewerTransition}
                    aria-label={t('zoomImage', { number })}
                    aria-hidden={viewerOpen}
                    tabIndex={viewerOpen ? -1 : 0}
                    onClick={(event) => {
                        event.currentTarget.focus();
                        setInstantMotion(event.detail === 0);
                        setViewerOpen(true);
                    }}
                    style={{ visibility: viewerOpen ? 'hidden' : 'visible', pointerEvents: viewerOpen ? 'none' : undefined }}
                    className="block w-full cursor-zoom-in touch-manipulation overflow-hidden rounded-2xl border border-border/70 bg-muted/20 focus-visible:outline-2 focus-visible:outline-ring"
                >
                    <motion.img
                        layoutId={`${viewerId}-image`}
                        layoutDependency={false}
                        transition={viewerTransition}
                        src={src}
                        alt={t('generatedImage', { number })}
                        loading="lazy"
                        decoding="async"
                        draggable={false}
                        referrerPolicy="no-referrer"
                        onError={() => setFailedSrc(src)}
                        onLoad={() => setFailedSrc(null)}
                        className="mx-auto max-h-[40dvh] max-w-full object-contain"
                    />
                </motion.button>
            )}
            {imageActions}
            <AnimatePresence initial={false} custom={backdropTransition}>
                {viewerOpen && (
                    <>
                        {createPortal(
                            <motion.div
                                key={`${viewerId}-backdrop`}
                                aria-hidden="true"
                                initial={{ opacity: 0 }}
                                animate={{ opacity: 1 }}
                                exit="closed"
                                variants={{ closed: (transition: Transition) => ({ opacity: 0, transition }) }}
                                transition={backdropTransition}
                                onClick={(event) => closeViewer(event.detail === 0)}
                                className="fixed inset-0 z-[60] bg-white/40 backdrop-blur-xs dark:bg-black/40"
                            />,
                            document.body,
                        )}
                        <MorphingDialogOverlayLayer
                            layoutId={viewerLayoutId}
                            transition={viewerTransition}
                            onClose={() => closeViewer(true)}
                            panelClassName="relative flex h-[min(880px,calc(100dvh-2rem))] w-[min(1100px,calc(100vw-2rem))] flex-col overflow-hidden p-4 text-card-foreground shadow-xl md:p-5"
                        >
                            <div role="dialog" aria-modal="true" aria-label={t('generatedImage', { number })} className="flex h-full min-h-0 flex-col gap-4">
                                <div className="flex shrink-0 items-center justify-between gap-3">
                                    <h3 className="min-w-0 text-sm font-semibold">{t('generatedImage', { number })}</h3>
                                    <button
                                        type="button"
                                        onClick={(event) => closeViewer(event.detail === 0)}
                                        aria-label={t('closeImage')}
                                        className="flex size-11 shrink-0 touch-manipulation items-center justify-center rounded-lg bg-muted/60 text-muted-foreground transition-[background-color,color,transform] duration-150 hover:bg-muted hover:text-foreground focus-visible:outline-2 focus-visible:outline-ring active:scale-95 motion-reduce:transition-none motion-reduce:transform-none"
                                    >
                                        <X className="size-4" aria-hidden="true" />
                                    </button>
                                </div>
                                <div
                                    onClick={(event) => { if (event.target === event.currentTarget) closeViewer(event.detail === 0); }}
                                    className="flex min-h-0 flex-1 items-center justify-center overflow-hidden rounded-2xl border border-border/60 bg-muted/20 p-3"
                                >
                                    {failed ? (
                                        <p className="text-center text-sm text-destructive">{t('imageLoadFailed')}</p>
                                    ) : (
                                        <motion.img
                                            layoutId={`${viewerLayoutId}-image`}
                                            layoutDependency={true}
                                            transition={viewerTransition}
                                            src={src}
                                            alt={t('generatedImage', { number })}
                                            decoding="async"
                                            referrerPolicy="no-referrer"
                                            onError={() => setFailedSrc(src)}
                                            className="max-h-full max-w-full object-contain"
                                        />
                                    )}
                                </div>
                                {imageActions}
                            </div>
                        </MorphingDialogOverlayLayer>
                    </>
                )}
            </AnimatePresence>
        </div>
    );

    // 图片层显式响应实时偏好；全局 user 策略继续管理其他动效。
    return <MotionConfig reducedMotion="never">{imageView}</MotionConfig>;
}

/**
 * 生成图片预览区：独立折叠状态，默认展开；收起时保留已加载的图片节点。
 */
function LogImagePreview({ images }: { images: readonly LogResponseImage[] }) {
    const t = useTranslations('log.card');
    const [expanded, setExpanded] = useState(true);
    const panelId = useId();

    return (
        <div className="flex min-w-0 flex-col border-b border-border/70">
            <button
                type="button"
                aria-expanded={expanded}
                aria-controls={panelId}
                aria-label={expanded ? t('collapseImages') : t('expandImages')}
                onClick={() => setExpanded((value) => !value)}
                className="focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring flex w-full min-w-0 flex-wrap items-center gap-2 px-3 py-2 text-left transition-colors motion-reduce:transition-none hover:bg-muted md:px-4"
            >
                <span className="min-w-0 text-xs font-medium text-foreground">
                    {t('generatedImages', { count: images.length })}
                </span>
                <ChevronDown className={cn('ml-auto size-4 shrink-0 text-muted-foreground transition-transform duration-150 motion-reduce:transition-none', expanded && 'rotate-180')} />
            </button>
            <AnimatePresence initial={false}>
                {expanded && (
                    <motion.div
                        id={panelId}
                        initial={{ opacity: 0, height: 0 }}
                        animate={{ opacity: 1, height: 'auto' }}
                        exit={{ opacity: 0, height: 0 }}
                        transition={{ duration: 0.18, ease: EASING.easeOutCubic }}
                        className="overflow-hidden border-t border-border/70 bg-background/20"
                    >
                        <div className="flex flex-col gap-3 p-3 md:p-4">
                            {images.map((image, index) => (
                                <GeneratedImage key={index} src={image.src} number={index + 1} />
                            ))}
                        </div>
                    </motion.div>
                )}
            </AnimatePresence>
        </div>
    );
}

export interface LogBodyContentProps {
    /** 已保存的正文；undefined 或空串表示尚未加载或不存在。 */
    content: string | undefined;
    /** 响应正文的保存元数据；请求侧与旧记录不提供。 */
    preview?: LogContentPreview;
    /** 后端的截断标记；配合保存元数据判定有损，缺少元数据时由调用方展示原有徽标。 */
    truncated?: boolean;
    /** 无正文时展示的占位文案。 */
    fallbackText: string;
    /** 复制/下载已保存内容时的标识；省略时不提供这两个操作。 */
    storedLabel?: string;
    /** 生成图片预览；仅响应侧传入，请求侧不展示生成结果。 */
    images?: readonly LogResponseImage[];
}

/**
 * 请求/响应/实时/历史共用的正文视图：保存元数据提示、树视图与文本视图切换，
 * 复制与下载当前正文。有损时各视图和导出内容都不代表原始全文。
 */
export function LogBodyContent({
    content,
    preview,
    truncated,
    fallbackText,
    storedLabel,
    images,
}: LogBodyContentProps) {
    const { resolvedTheme } = useTheme();
    const { isOpen } = useMorphingDialog();
    const prefersReducedMotion = useReducedMotion();
    const t = useTranslations('log.card');
    const copyT = useTranslations('common.copy');
    const [shouldRender, setShouldRender] = useState(false);
    const [view, setView] = useState<BodyView>('tree');
    const [copied, setCopied] = useState(false);
    const copiedTimerRef = useRef<number | null>(null);
    const copyButtonRef = useRef<HTMLButtonElement>(null);

    const parsed = useMemo(() => {
        if (!content) return { isJson: false, structured: false, data: null as unknown };
        try {
            const data = JSON.parse(content) as unknown;
            return { isJson: true, structured: data !== null && typeof data === 'object', data };
        } catch {
            return { isJson: false, structured: false, data: null as unknown };
        }
    }, [content]);

    useEffect(() => {
        if (!isOpen) return;
        const frame = requestAnimationFrame(() => setShouldRender(true));
        return () => cancelAnimationFrame(frame);
    }, [isOpen]);

    useEffect(() => () => {
        if (copiedTimerRef.current) window.clearTimeout(copiedTimerRef.current);
    }, []);

    const omissionsByPath = useMemo(() => {
        const map = new Map<string, LogContentOmission>();
        for (const omission of preview?.omissions ?? []) map.set(omission.path, omission);
        return map;
    }, [preview]);

    const handleCopy = useCallback(async () => {
        if (!content) return;
        try {
            // 正文可能很大，等待写入真正完成后再标记成功；共享实现已同时覆盖 execCommand 兜底。
            await copyText(content);
        } catch (cause) {
            // 复制确实失败：清掉上一次的成功勾选与计时，避免误导。
            if (copiedTimerRef.current) {
                window.clearTimeout(copiedTimerRef.current);
                copiedTimerRef.current = null;
            }
            setCopied(false);
            toast.error(copyT('failed'), {
                description: cause instanceof Error ? cause.message : String(cause),
            });
            return;
        } finally {
            // 无论成败都恢复复制按钮焦点，避免焦点落回 body。
            copyButtonRef.current?.focus();
        }
        setCopied(true);
        toast.success(copyT('success'));
        if (copiedTimerRef.current) window.clearTimeout(copiedTimerRef.current);
        copiedTimerRef.current = window.setTimeout(() => setCopied(false), 2000);
    }, [content, copyT]);

    const handleDownload = useCallback(() => {
        if (!content) return;
        try {
            const blob = new Blob([content], {
                type: parsed.isJson ? 'application/json' : 'text/plain;charset=utf-8',
            });
            const url = URL.createObjectURL(blob);
            try {
                const anchor = document.createElement('a');
                anchor.href = url;
                anchor.download = `${storedLabel ?? 'octopus-log-body'}.${parsed.isJson ? 'json' : 'txt'}`;
                document.body.appendChild(anchor);
                anchor.click();
                anchor.remove();
            } finally {
                URL.revokeObjectURL(url);
            }
        } catch (cause) {
            toast.error(t('downloadFailed'), { description: cause instanceof Error ? cause.message : String(cause) });
        }
    }, [content, parsed.isJson, storedLabel, t]);

    const textPreview = useMemo(() => {
        if (!content) return '';
        if (content.length <= textPreviewMaxChars) return content;
        // 只遍历有界前缀，按 Unicode 码点计数，避免切断 emoji 的代理对。
        return Array.from(content.slice(0, textPreviewMaxChars * 2)).slice(0, textPreviewMaxChars).join('');
    }, [content]);
    const textPreviewLimited = Boolean(content && textPreview.length < content.length);
    const activeView: BodyView = parsed.structured ? view : 'text';
    const canStore = Boolean(content) && Boolean(storedLabel);
    // 视图切换只取决于已加载的结构化内容；复制/下载才需要已保存内容标识。
    const canSwitchView = Boolean(content) && parsed.structured;
    const iconSwapTransition: Transition = prefersReducedMotion ? REDUCED_MOTION_TRANSITION : { duration: 0.15 };
    const bodySwapTransition: Transition = prefersReducedMotion ? REDUCED_MOTION_TRANSITION : { duration: 0.18 };

    return (
        <div className="flex min-w-0 flex-col">
            <LogLossNotice preview={preview} truncated={truncated} />
            {content && (canSwitchView || canStore) && (
                <div className="flex min-w-0 flex-wrap items-center gap-1.5 border-b border-border/70 px-3 py-1.5 md:px-4">
                    {canSwitchView && (
                        <div role="group" aria-label={t('viewMode')} className="flex shrink-0 items-center gap-1">
                            <button
                                type="button"
                                aria-pressed={activeView === 'tree'}
                                aria-label={t('viewTree')}
                                onClick={() => setView('tree')}
                                className={cn("focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring", 'flex items-center gap-1 rounded-md px-1.5 py-1 text-[11px] transition-colors motion-reduce:transition-none',
                                    activeView === 'tree'
                                        ? 'bg-primary/10 text-foreground'
                                        : 'text-muted-foreground hover:bg-muted hover:text-foreground',
                                )}
                            >
                                <Braces className="size-3.5 shrink-0" aria-hidden="true" />
                                {t('viewTree')}
                            </button>
                            <button
                                type="button"
                                aria-pressed={activeView === 'text'}
                                aria-label={t('viewText')}
                                onClick={() => setView('text')}
                                className={cn("focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring", 'flex items-center gap-1 rounded-md px-1.5 py-1 text-[11px] transition-colors motion-reduce:transition-none',
                                    activeView === 'text'
                                        ? 'bg-primary/10 text-foreground'
                                        : 'text-muted-foreground hover:bg-muted hover:text-foreground',
                                )}
                            >
                                <FileText className="size-3.5 shrink-0" aria-hidden="true" />
                                {t('viewText')}
                            </button>
                        </div>
                    )}
                    {canStore && (
                        <div className="ml-auto flex shrink-0 items-center gap-1">
                            <button
                                type="button"
                                ref={copyButtonRef}
                                onClick={() => void handleCopy()}
                                aria-label={t('copyContent')}
                                title={t('copyContent')}
                                className="focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring flex items-center gap-1 rounded-md px-1.5 py-1 text-[11px] text-muted-foreground transition-colors motion-reduce:transition-none hover:bg-muted hover:text-foreground"
                            >
                                <AnimatePresence mode="wait" initial={false}>
                                    {copied ? (
                                        <motion.span key="check" initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }} transition={iconSwapTransition}>
                                            <Check className="size-3.5 shrink-0" aria-hidden="true" />
                                        </motion.span>
                                    ) : (
                                        <motion.span key="copy" initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }} transition={iconSwapTransition}>
                                            <Copy className="size-3.5 shrink-0" aria-hidden="true" />
                                        </motion.span>
                                    )}
                                </AnimatePresence>
                                {t('copyContent')}
                            </button>
                            <button
                                type="button"
                                onClick={handleDownload}
                                aria-label={t('downloadContent')}
                                title={t('downloadContent')}
                                className="focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring flex items-center gap-1 rounded-md px-1.5 py-1 text-[11px] text-muted-foreground transition-colors motion-reduce:transition-none hover:bg-muted hover:text-foreground"
                            >
                                <Download className="size-3.5 shrink-0" aria-hidden="true" />
                                {t('downloadContent')}
                            </button>
                        </div>
                    )}
                </div>
            )}
            {activeView === 'text' && textPreviewLimited && (
                <div className="flex min-w-0 items-start gap-2 border-b border-border/70 bg-muted/50 px-3 py-2 text-xs leading-relaxed text-muted-foreground md:px-4">
                    <Info className="mt-0.5 size-3.5 shrink-0 text-muted-foreground" aria-hidden="true" />
                    <p className="min-w-0 break-words">
                        {t(canStore ? 'textPreviewLimited' : 'textPreviewLimitedStreaming', { count: textPreviewMaxChars })}
                    </p>
                </div>
            )}
            {shouldRender && images && images.length > 0 && <LogImagePreview images={images} />}
            {!content ? (
                <pre className="p-4 text-xs leading-relaxed whitespace-pre-wrap wrap-break-word text-muted-foreground">
                    {fallbackText}
                </pre>
            ) : (
                <AnimatePresence mode={prefersReducedMotion ? 'sync' : 'wait'}>
                    {!shouldRender ? (
                        <motion.div
                            key="loading"
                            initial={{ opacity: 0 }}
                            animate={{ opacity: 1 }}
                            exit={{ opacity: 0 }}
                            transition={bodySwapTransition}
                            className="flex h-full items-center justify-center p-4"
                        >
                            <Loader2 className="size-5 animate-spin motion-reduce:animate-none text-muted-foreground" aria-hidden="true" />
                        </motion.div>
                    ) : parsed.structured && activeView === 'tree' ? (
                        <motion.div
                            key="tree"
                            initial={{ opacity: 0 }}
                            animate={{ opacity: 1 }}
                            exit={{ opacity: 0 }}
                            transition={bodySwapTransition}
                            className="p-4"
                        >
                            <JsonView
                                value={parsed.data as object}
                                style={{
                                    ...(resolvedTheme === 'dark' ? githubDarkTheme : githubLightTheme),
                                    fontSize: '12px',
                                    fontFamily: 'ui-monospace, SFMono-Regular, "SF Mono", Menlo, Consolas, monospace',
                                    backgroundColor: 'transparent',
                                }}
                                displayDataTypes={false}
                                displayObjectSize={false}
                                // 长字符串按库的能力先折叠，点击字段即可展开查看已保存的完整值。
                                shortenTextAfterLength={120}
                                shouldExpandNodeInitially={(_isExpanded, { level }) => level <= initialExpandLevel}
                            >
                                <JsonView.KeyName
                                    as="span"
                                    // 树内只标注被省略的字段路径，不补占位值，避免把有损内容当作完整展示。
                                    render={(props, result) => {
                                        const omission = omissionsByPath.get(pointerFromKeys(result.keys));
                                        if (!omission) return undefined;
                                        return (
                                            <span className={props.className} style={props.style}>
                                                {props.children}
                                                <span
                                                    className="ml-1 shrink-0 rounded bg-amber-500/15 px-1 text-[10px] text-amber-700 dark:text-amber-300"
                                                    title={`${t('omittedField')} · ${t(OMISSION_KIND_KEYS[omission.kind])}`}
                                                >
                                                    {t('omitted')}
                                                </span>
                                            </span>
                                        );
                                    }}
                                />
                            </JsonView>
                        </motion.div>
                    ) : (
                        <motion.div
                            key="text"
                            initial={{ opacity: 0 }}
                            animate={{ opacity: 1 }}
                            exit={{ opacity: 0 }}
                            transition={bodySwapTransition}
                            className="flex min-w-0 flex-col"
                        >
                            <pre className="p-4 font-mono text-xs leading-relaxed whitespace-pre-wrap wrap-break-word text-muted-foreground">
                                {textPreview}
                            </pre>
                            {textPreviewLimited && (
                                <p className="border-t border-border/70 bg-muted/50 px-3 py-2 text-xs leading-relaxed text-muted-foreground md:px-4">
                                    {t(canStore ? 'textPreviewFooter' : 'textPreviewFooterStreaming')}
                                </p>
                            )}
                        </motion.div>
                    )}
                </AnimatePresence>
            )}
        </div>
    );
}
