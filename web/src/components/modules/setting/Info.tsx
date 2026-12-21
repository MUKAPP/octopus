import { useTranslations } from 'use-intl';
import { Info, Tag, Github, AlertTriangle, Download, Loader2 } from 'lucide-react';
import { CopyIconButton } from '@/components/common/CopyButton';
import { APP_VERSION, GITHUB_REPO, BINARIES_RELEASE_TAG } from '@/lib/info';
import { useLatestInfo, useNowVersion } from '@/api/update';
import { Button } from '@/components/ui/button';
import { getAppBasePath } from '@/lib/base-url';
import { isOctopusCacheName, isFontCacheName } from '@/lib/sw';

export function SettingInfo() {
    const t = useTranslations('setting');
    const nowVersionQuery = useNowVersion();
    const latestInfoQuery = useLatestInfo(nowVersionQuery.data);

    const backendNowVersion = nowVersionQuery.data || '';
    const latestVersion = latestInfoQuery.data?.tag_name || '';

    // 前端版本与后端当前版本不一致 → 浏览器缓存问题
    const isCacheMismatch = !!backendNowVersion && backendNowVersion !== APP_VERSION;
    // 构建版本（dev-<sha7>，容器与二进制部署一致）参与更新提示；源码运行（dev）不会收到更新提示。
    const hasNewVersion = /^dev-[0-9a-f]{7}$/i.test(backendNowVersion)
        && !!latestVersion
        && latestVersion !== backendNowVersion;

    const clearCacheAndReload = async () => {
        const basePath = getAppBasePath();
        // 从主线程清理当前应用目录的缓存，但保留共享字体缓存
        if ('caches' in window) {
            const names = await caches.keys();
            await Promise.all(
                names
                    .filter((name) => isOctopusCacheName(name, basePath) && !isFontCacheName(name))
                    .map((name) => caches.delete(name))
            );
        }
        // 只注销当前应用目录的 SW，下次加载会重新注册
        if ('serviceWorker' in navigator) {
            const registrations = await navigator.serviceWorker.getRegistrations();
            const scope = new URL(basePath, window.location.origin).href;
            await Promise.all(
                registrations
                    .filter((reg) => reg.scope === scope)
                    .map((reg) => reg.unregister())
            );
        }
        // 强制刷新（跳过缓存）
        window.location.reload();
    };

    const handleForceRefresh = () => {
        clearCacheAndReload();
    };


    return (
        <div className="rounded-3xl border border-border bg-card p-6 space-y-5">
            <h2 className="text-lg font-bold text-card-foreground flex items-center gap-2">
                <Info className="h-5 w-5" />
                {t('info.title')}
            </h2>
            {/* GitHub 仓库 */}
            <div className="flex items-center justify-between gap-4">
                <div className="flex items-center gap-3">
                    <Github className="h-5 w-5 text-muted-foreground" />
                    <span className="text-sm font-medium">{t('info.github')}</span>
                </div>
                <a
                    href={GITHUB_REPO}
                    target="_blank"
                    rel="noopener noreferrer"
                    className="text-sm text-primary hover:underline"
                >
                    {GITHUB_REPO.replace('https://github.com/', '')}
                </a>
            </div>
            {/* 当前版本 */}
            <div className="flex items-center justify-between gap-4">
                <div className="flex items-center gap-3">
                    <Tag className="h-5 w-5 text-muted-foreground" />
                    <span className="text-sm font-medium">{t('info.currentVersion')}</span>
                </div>
                <div className="flex items-center gap-2">
                    {nowVersionQuery.isLoading ? (
                        <Loader2 className="size-4 animate-spin motion-reduce:animate-none text-muted-foreground" />
                    ) : (
                        <code className="text-sm font-mono text-muted-foreground">
                            {backendNowVersion || t('info.unknown')}
                        </code>
                    )}
                </div>
            </div>

            {/* 最新版本 */}
            <div className="flex items-center justify-between gap-4">
                <div className="flex items-center gap-3">
                    <Download className="h-5 w-5 text-muted-foreground" />
                    <span className="text-sm font-medium">{t('info.latestVersion')}</span>
                </div>
                <div className="flex items-center gap-2">
                    {latestInfoQuery.isLoading ? (
                        <Loader2 className="size-4 animate-spin motion-reduce:animate-none text-muted-foreground" />
                    ) : (
                        <code className="text-sm font-mono text-muted-foreground">
                            {latestVersion || t('info.unknown')}
                        </code>
                    )}
                </div>
            </div>

            {/* 浏览器缓存问题警告 */}
            {isCacheMismatch && (
                <div className="p-3 bg-destructive/10 border border-destructive/20 rounded-xl space-y-2">
                    <div className="flex items-start gap-3">
                        <AlertTriangle className="h-5 w-5 text-destructive shrink-0 mt-0.5" />
                        <div className="flex-1 space-y-1">
                            <p className="text-sm text-destructive font-medium">
                                {t('info.versionMismatch')}
                            </p>
                            <p className="text-xs text-muted-foreground">
                                {t('info.versionMismatchHint', { frontend: APP_VERSION, backend: backendNowVersion })}
                            </p>
                        </div>
                    </div>
                    <div className="flex justify-end">
                        <Button
                            variant="destructive"
                            size="sm"
                            onClick={handleForceRefresh}
                            className="rounded-xl"
                        >
                            {t('info.forceRefresh')}
                        </Button>
                    </div>
                </div>
            )}

            {hasNewVersion && (
                <div className="p-3 bg-primary/10 border border-primary/20 rounded-xl space-y-2">
                    <div className="flex items-start gap-3">
                        <Download className="h-5 w-5 text-primary shrink-0 mt-0.5" />
                        <div className="flex-1 space-y-1">
                            <p className="text-sm text-primary font-medium">
                                {t('info.newVersionAvailable')}
                            </p>
                            <p className="text-xs text-muted-foreground">
                                {t('info.newVersionAvailableHint')}
                            </p>
                            <div className="flex items-center gap-1.5 rounded-lg bg-muted px-2 py-1">
                                <code className="min-w-0 flex-1 overflow-x-auto whitespace-nowrap text-xs text-muted-foreground scrollbar">
                                    {t('info.dockerPullCommand')}
                                </code>
                                <CopyIconButton
                                    text={t('info.dockerPullCommand')}
                                    className="inline-flex size-6 shrink-0 items-center justify-center rounded-md text-muted-foreground transition-colors motion-reduce:transition-none hover:bg-background/60 hover:text-foreground"
                                    copyIconClassName="size-3.5"
                                    checkIconClassName="size-3.5 text-primary"
                                />
                            </div>
                            <a
                                href={`${GITHUB_REPO}/releases/tag/${BINARIES_RELEASE_TAG}`}
                                target="_blank"
                                rel="noopener noreferrer"
                                className="inline-block text-xs text-primary hover:underline"
                            >
                                {t('info.binaryDownload')}
                            </a>
                        </div>
                    </div>
                </div>
            )}
        </div>
    );
}
