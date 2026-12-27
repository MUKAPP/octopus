import { useTranslations } from 'use-intl';
import { useTheme } from '@/provider/theme-context';
import { toast } from '@/components/common/Toast';
import { useAPIKeyDashboardStats } from '@/api/apikey';
import { useAuthStore } from '@/api/user';
import { useSettingStore } from '@/stores/setting';
import { AnimatedNumber } from '@/components/common/AnimatedNumber';
import Logo from '@/components/modules/logo';
import { PageWrapper } from '@/components/common/PageWrapper';
import { CopyIconButton } from '@/components/common/CopyButton';
import { copyText } from '@/lib/clipboard';
import { formatMoneyParts } from '@/lib/utils';
import { useCallback } from 'react';
import type { JSX } from 'react';
import {
    ArrowDownToLine,
    ArrowUpFromLine,
    DollarSign,
    CheckCircle,
    XCircle,
    KeyRound,
    LogOut,
    Calendar,
    Wallet,
    Sun,
    Moon,
    Languages,
    Zap,
    Layers,
    Clock,
    Loader2
} from 'lucide-react';
import { InlineRetry } from '@/components/common/InlineRetry';
import { Button } from '@/components/ui/button';
import { Progress } from '@/components/ui/progress';
import dayjs from 'dayjs';

export function APIKeyDashboard() {
    const t = useTranslations('apiKeyDashboard');
    const tCommon = useTranslations('common');
    const tCopy = useTranslations('common.copy');
    const { data, error, isLoading, isFetching, refetch } = useAPIKeyDashboardStats();
    const { logout } = useAuthStore();
    const { resolvedTheme, setTheme } = useTheme();
    const { locale, setLocale } = useSettingStore();

    const copyWithToast = useCallback(
        async (text: string, label: string) => {
            try {
                await copyText(text);
                // 文案走 i18n，避免中文界面出现固定的英文 "copied"。
                toast.success(tCopy('success'), { description: label });
                return true;
            } catch (cause) {
                toast.error(tCopy('failed'), {
                    description: cause instanceof Error ? cause.message : String(cause),
                });
                return false;
            }
        },
        [tCopy]
    );

    if (isLoading) {
        return (
            <div className="min-h-dvh flex items-center justify-center pt-(--safe-area-top) pr-(--safe-area-right) pb-(--safe-area-bottom) pl-(--safe-area-left)">
                <Loader2 className="size-8 animate-spin motion-reduce:animate-none text-muted-foreground" role="status" aria-label={t('loading')} />
            </div>
        );
    }

    if (error || !data) {
        return (
            <div className="min-h-dvh flex items-center justify-center pt-(--safe-area-top) pr-(--safe-area-right) pb-(--safe-area-bottom) pl-(--safe-area-left)">
                <div className="text-center space-y-4">
                    <p className="text-destructive font-medium">{t('error')}</p>
                    <div className="flex items-center justify-center gap-2">
                        <InlineRetry
                            label={tCommon('listRetry')}
                            onRetry={() => refetch()}
                            isRetrying={isFetching}
                        />
                        <Button onClick={logout} variant="outline">
                            {t('logout')}
                        </Button>
                    </div>
                </div>
            </div>
        );
    }

    const { stats, info } = data;

    // Quota calculations
    const usedCost = stats.total_cost.raw;
    const maxCost = info.max_cost || 0;

    // Expiry calculations
    const expireAt = info.expire_at ? dayjs.unix(info.expire_at) : null;
    const isExpired = expireAt ? expireAt.isBefore(dayjs()) : false;
    const daysUntilExpire = expireAt ? expireAt.diff(dayjs(), 'day') : null;

    const supportedModels = info.supported_models
        ? info.supported_models
            .split(',')
            .map((m) => m.trim())
            .filter(Boolean)
        : [];

    const supportedModelButtons: JSX.Element[] = supportedModels.map((model) => (
        <Button
            key={model}
            variant="secondary"
            size="sm"
            className="h-8 rounded-lg px-3 text-sm transition-colors hover:bg-primary hover:text-primary-foreground"
            onClick={() => void copyWithToast(model, model)}
        >
            {model}
        </Button>
    ));

    const toggleTheme = () => setTheme(resolvedTheme === 'dark' ? 'light' : 'dark');
    const toggleLanguage = () => {
        if (locale === 'zh_hans') setLocale('zh_hant');
        else if (locale === 'zh_hant') setLocale('en');
        else setLocale('zh_hans');
    };

    const totalCostParts = formatMoneyParts(stats.total_cost);
    const inputCostParts = formatMoneyParts(stats.input_cost);
    const outputCostParts = formatMoneyParts(stats.output_cost);

    return (
        <div className="mx-auto max-w-6xl pt-(--safe-area-top) pb-(--safe-area-bottom) pl-[calc(0.75rem+var(--safe-area-left))] pr-[calc(0.75rem+var(--safe-area-right))] md:pl-[calc(1.5rem+var(--safe-area-left))] md:pr-[calc(1.5rem+var(--safe-area-right))]">
            {/* Header - Consistent with app.tsx */}
            <header className="my-6 flex items-center gap-2 px-2">
                <Logo size={48} />
                <h1 className="ml-2 flex-1 truncate text-2xl font-bold tracking-tight">Octopus</h1>
                <div className="flex items-center gap-2">
                    <Button
                        variant="ghost"
                        size="icon"
                        onClick={toggleTheme}
                        aria-label={resolvedTheme === 'dark' ? t('switchToLightTheme') : t('switchToDarkTheme')}
                        className="rounded-xl hover:bg-accent hover:text-accent-foreground"
                    >
                        <Sun className="size-4 rotate-0 scale-100 opacity-100 transition-[transform,opacity] motion-reduce:transition-none dark:-rotate-90 dark:scale-90 dark:opacity-0" />
                        <Moon className="absolute size-4 rotate-90 scale-90 opacity-0 transition-[transform,opacity] motion-reduce:transition-none dark:rotate-0 dark:scale-100 dark:opacity-100" />
                    </Button>
                    <Button
                        variant="ghost"
                        size="icon"
                        onClick={toggleLanguage}
                        aria-label={t('switchLanguage')}
                        className="rounded-xl hover:bg-accent hover:text-accent-foreground"
                    >
                        <Languages className="size-4" />
                    </Button>
                    <div className="w-px h-6 bg-border mx-1" />
                    <Button
                        variant="ghost"
                        size="icon"
                        onClick={logout}
                        aria-label={t('logout')}
                        className="rounded-xl hover:bg-destructive/10 hover:text-destructive"
                    >
                        <LogOut className="size-4" />
                    </Button>
                </div>
            </header>

            <main className="mb-10">
                <PageWrapper className="space-y-6">
                    {/* Hero: Identity + Limits */}
                    <div className="overflow-hidden rounded-3xl border bg-card">
                        <div className="grid grid-cols-1 md:grid-cols-2">
                            {/* Left: Key Info */}
                            <div className="p-6 md:p-8 flex flex-col relative">
                                <KeyRound aria-hidden="true" className="pointer-events-none absolute top-6 right-6 h-27 w-27 text-muted-foreground/10" />
                                <h2 className="text-2xl font-bold truncate pr-16">{info.name}</h2>
                                <div className="mt-4 flex items-center gap-2 rounded-xl border border-border/50 bg-muted/50 p-3">
                                    <code className="flex-1 font-mono text-sm truncate">
                                        {info.api_key.slice(0, 11)}********{info.api_key.slice(-4)}
                                    </code>
                                    <CopyIconButton
                                        text={info.api_key}
                                        className="flex size-8 items-center justify-center rounded-lg bg-primary/10 text-primary transition-[color,background-color,transform] motion-reduce:transition-none hover:bg-primary hover:text-primary-foreground active:scale-95 motion-reduce:active:scale-100"
                                        copyIconClassName="size-4"
                                        checkIconClassName="size-4"
                                    />
                                </div>
                                {/* Expiry & Quota inline */}
                                <div className="mt-auto pt-6 text-sm">
                                    <div className="flex items-center justify-between gap-2">
                                        <span className="flex items-center gap-2 text-muted-foreground"><Calendar className="w-4 h-4 shrink-0" />{t('expireAt')}</span>
                                        {expireAt ? (
                                            <span className={`font-medium text-right ${isExpired ? 'text-destructive' : ''}`}>
                                                {expireAt.format('YYYY-MM-DD HH:mm')}
                                                {!isExpired && daysUntilExpire !== null && <span className="ml-2 text-xs bg-secondary px-2 py-0.5 rounded-full">{t('daysLeft', { days: daysUntilExpire })}</span>}
                                                {isExpired && <span className="ml-2 text-xs bg-destructive/10 text-destructive px-2 py-0.5 rounded-full">{t('expired')}</span>}
                                            </span>
                                        ) : (
                                            <span className="font-medium">{t('neverExpire')}</span>
                                        )}
                                    </div>
                                </div>
                            </div>
                            {/* Right: Quota visual */}
                            <div className="relative flex flex-col justify-center border-t bg-muted/30 p-6 md:border-l md:border-t-0 md:p-8">
                                <Wallet aria-hidden="true" className="pointer-events-none absolute top-6 right-6 h-27 w-27 text-muted-foreground/10" />
                                <div className="text-lg text-muted-foreground uppercase tracking-wider mb-2">{t('totalCost')}</div>
                                <div className="text-4xl sm:text-6xl font-bold text-chart-1 tabular-nums">
                                    {totalCostParts.prefix && <span className="text-2xl sm:text-3xl font-normal text-muted-foreground mr-0.5">{totalCostParts.prefix}</span>}
                                    <AnimatedNumber value={totalCostParts.value} />
                                    {totalCostParts.suffix && <span className="text-lg font-normal text-muted-foreground ml-1">{totalCostParts.suffix}</span>}
                                </div>
                                {maxCost > 0 && (
                                    <div className="mt-4">
                                        <Progress value={Math.min(100, (usedCost / maxCost) * 100)} className="h-4 *:data-[slot=progress-indicator]:bg-chart-1" />
                                        <div className="flex justify-between text-sm text-muted-foreground mt-1 tabular-nums">
                                            <span>$0.00</span>
                                            <span>${maxCost.toFixed(2)}</span>
                                        </div>
                                    </div>
                                )}
                            </div>
                        </div>
                    </div>

                    {/* Row 2: Request Health */}
                    <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 md:grid-cols-4">
                        <div className="rounded-3xl border bg-card p-5">
                            <div className="mb-3 flex items-center gap-2 text-xs text-muted-foreground">
                                <CheckCircle className="size-4 text-chart-2" />
                                {t('successRequests')}
                            </div>
                            <div className="text-2xl font-bold">
                                <AnimatedNumber value={stats.request_success.formatted.value} />
                                <span className="ml-1 text-sm font-normal text-muted-foreground">{stats.request_success.formatted.unit}</span>
                            </div>
                        </div>

                        <div className="rounded-3xl border bg-card p-5">
                            <div className="mb-3 flex items-center gap-2 text-xs text-muted-foreground">
                                <XCircle className="size-4 text-destructive" />
                                {t('failedRequests')}
                            </div>
                            <div className="text-2xl font-bold">
                                <AnimatedNumber value={stats.request_failed.formatted.value} />
                                <span className="ml-1 text-sm font-normal text-muted-foreground">{stats.request_failed.formatted.unit}</span>
                            </div>
                        </div>

                        <div className="rounded-3xl border bg-card p-5">
                            <div className="mb-3 flex items-center gap-2 text-xs text-muted-foreground">
                                <Zap className="size-4 text-chart-4" />
                                {t('requestCount')}
                            </div>
                            <div className="text-2xl font-bold">
                                <AnimatedNumber value={stats.request_count.formatted.value} />
                                <span className="ml-1 text-sm font-normal text-muted-foreground">{stats.request_count.formatted.unit}</span>
                            </div>
                        </div>

                        <div className="rounded-3xl border bg-card p-5">
                            <div className="mb-3 flex items-center gap-2 text-xs text-muted-foreground">
                                <Clock className="size-4 text-chart-5" />
                                {t('timeConsumed')}
                            </div>
                            <div className="text-2xl font-bold">
                                <AnimatedNumber value={stats.wait_time.formatted.value} />
                                <span className="ml-1 text-sm font-normal text-muted-foreground">{stats.wait_time.formatted.unit}</span>
                            </div>
                        </div>
                    </div>

                    {/* Row 3: Token & Cost breakdown */}
                    <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
                        {/* Token breakdown */}
                        <div className="rounded-3xl border bg-card p-6">
                            <div className="mb-4 flex flex-col gap-2 sm:flex-row sm:items-center">
                                <div className="flex items-center gap-2">
                                    <Zap className="w-5 h-5 text-chart-4" />
                                    <span className="font-semibold">{t('totalToken')}</span>
                                </div>
                                <span className="text-2xl font-bold sm:ml-auto"><AnimatedNumber value={stats.total_token.formatted.value} /><span className="ml-1 text-sm font-normal text-muted-foreground">{stats.total_token.formatted.unit}</span></span>
                            </div>
                            <div className="grid grid-cols-1 gap-4 border-t border-border/50 pt-4 sm:grid-cols-2">
                                <div>
                                    <div className="flex items-center gap-1.5 text-xs text-muted-foreground mb-1"><ArrowDownToLine className="w-3.5 h-3.5" />{t('inputTokens')}</div>
                                    <div className="text-lg font-semibold"><AnimatedNumber value={stats.input_token.formatted.value} /><span className="text-xs font-normal text-muted-foreground ml-1">{stats.input_token.formatted.unit}</span></div>
                                </div>
                                <div>
                                    <div className="flex items-center gap-1.5 text-xs text-muted-foreground mb-1"><ArrowUpFromLine className="w-3.5 h-3.5" />{t('outputTokens')}</div>
                                    <div className="text-lg font-semibold"><AnimatedNumber value={stats.output_token.formatted.value} /><span className="text-xs font-normal text-muted-foreground ml-1">{stats.output_token.formatted.unit}</span></div>
                                </div>
                            </div>
                        </div>
                        {/* Cost breakdown */}
                        <div className="rounded-3xl border bg-card p-6">
                            <div className="mb-4 flex flex-col gap-2 sm:flex-row sm:items-center">
                                <div className="flex items-center gap-2">
                                    <DollarSign className="w-5 h-5 text-chart-1" />
                                    <span className="font-semibold">{t('totalCost')}</span>
                                </div>
                                <span className="text-2xl font-bold tabular-nums sm:ml-auto">
                                    {totalCostParts.prefix && <span className="mr-0.5 text-sm font-normal text-muted-foreground">{totalCostParts.prefix}</span>}
                                    <AnimatedNumber value={totalCostParts.value} />
                                    {totalCostParts.suffix && <span className="ml-1 text-sm font-normal text-muted-foreground">{totalCostParts.suffix}</span>}
                                </span>
                            </div>
                            <div className="grid grid-cols-1 gap-4 border-t border-border/50 pt-4 sm:grid-cols-2">
                                <div>
                                    <div className="flex items-center gap-1.5 text-xs text-muted-foreground mb-1"><ArrowDownToLine className="w-3.5 h-3.5" />{t('inputCost')}</div>
                                    <div className="text-lg font-semibold tabular-nums">
                                        {inputCostParts.prefix && <span className="mr-0.5 text-xs font-normal text-muted-foreground">{inputCostParts.prefix}</span>}
                                        <AnimatedNumber value={inputCostParts.value} />
                                        {inputCostParts.suffix && <span className="text-xs font-normal text-muted-foreground ml-1">{inputCostParts.suffix}</span>}
                                    </div>
                                </div>
                                <div>
                                    <div className="flex items-center gap-1.5 text-xs text-muted-foreground mb-1"><ArrowUpFromLine className="w-3.5 h-3.5" />{t('outputCost')}</div>
                                    <div className="text-lg font-semibold tabular-nums">
                                        {outputCostParts.prefix && <span className="mr-0.5 text-xs font-normal text-muted-foreground">{outputCostParts.prefix}</span>}
                                        <AnimatedNumber value={outputCostParts.value} />
                                        {outputCostParts.suffix && <span className="text-xs font-normal text-muted-foreground ml-1">{outputCostParts.suffix}</span>}
                                    </div>
                                </div>
                            </div>
                        </div>
                    </div>

                    {/* Supported Models */}
                    {info.supported_models && info.supported_models.trim().length > 0 && (
                        <div className="rounded-3xl border bg-card p-6">
                            <div className="flex items-center gap-2 mb-4">
                                <Layers className="w-5 h-5 text-chart-3" />
                                <span className="font-semibold">{t('supportedModels')}</span>
                            </div>
                            <div className="flex flex-wrap gap-2">
                                {supportedModelButtons}
                            </div>
                        </div>
                    )}
                </PageWrapper>
            </main>
        </div>
    );
}
