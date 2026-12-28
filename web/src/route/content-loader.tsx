import { Suspense, useEffect, useMemo, useState } from 'react';
import { Loader2 } from 'lucide-react';
import { useTranslations } from 'use-intl';
import { Button } from '@/components/ui/button';
import { ExtensionBoundary, ExtensionErrorBoundary, extensionRegistry, useExtensionRevision } from '@/extensions';
import { useNavStore } from '@/components/modules/navbar';
import { CONTENT_MAP } from './config';
import { RouteErrorBoundary } from './route-error-boundary';

type RetryState = {
    routeId: string;
    attempt: number;
};

export function ContentLoader({ activeRoute }: { activeRoute: string }) {
    'use no memo'; // 同一路由的扩展组件会随外部注册表更新或移除。
    const t = useTranslations('route');
    const tNav = useTranslations('navbar');
    const rev = useExtensionRevision();
    const setActiveItem = useNavStore((s) => s.setActiveItem);
    const [retryState, setRetryState] = useState<RetryState>({
        routeId: activeRoute,
        attempt: 0,
    });
    const extPage = extensionRegistry.getPages().find((p) => p.id === activeRoute);
    const routeComponent = CONTENT_MAP[activeRoute];
    const retryAttempt = retryState.routeId === activeRoute ? retryState.attempt : 0;
    const Component = useMemo(
        () => (retryAttempt === 0 ? routeComponent : routeComponent?.retry()),
        [retryAttempt, routeComponent],
    );

    // 扩展卸载后若持久化路由指向已失效页面，自动回退首页。
    useEffect(() => {
        if (!routeComponent && !extPage && activeRoute !== 'home') {
            setActiveItem('home');
        }
    }, [activeRoute, extPage, routeComponent, setActiveItem]);

    const retry = () => {
        setRetryState((current) => ({
            routeId: activeRoute,
            attempt: current.routeId === activeRoute ? current.attempt + 1 : 1,
        }));
    };

    if (extPage) {
        const ExtComponent = extPage.component;
        return (
            <ExtensionErrorBoundary
                resetKey={`${extPage.id}-${rev}`}
                fallback={
                    <div className="flex h-full min-h-64 flex-col items-center justify-center gap-3 px-4" role="alert">
                        <p className="text-sm text-destructive">{extPage.extensionId}: {t('loadFailed')}</p>
                        <Button type="button" variant="outline" size="sm" onClick={() => setActiveItem('home')}>
                            {tNav('home')}
                        </Button>
                    </div>
                }
            >
                <div data-octopus-id={`ext.page.${extPage.id}`} className="flex w-full flex-1 flex-col">
                    <ExtComponent />
                </div>
            </ExtensionErrorBoundary>
        );
    }

    if (!Component) {
        return (
            <div className="flex h-full min-h-64 items-center justify-center px-4">
                <p className="text-muted-foreground">{t('notFound')}</p>
            </div>
        );
    }

    return (
        <RouteErrorBoundary
            key={`${activeRoute}-${retryAttempt}`}
            fallback={
                <div className="flex h-full min-h-64 flex-col items-center justify-center gap-3 px-4" role="alert">
                    <p className="text-sm text-destructive">{t('loadFailed')}</p>
                    <Button type="button" variant="outline" size="sm" onClick={retry}>
                        {t('retry')}
                    </Button>
                </div>
            }
        >
            <Suspense
                fallback={
                    <div className="flex h-full min-h-64 items-center justify-center gap-2 px-4" role="status">
                        <Loader2 className="size-5 animate-spin motion-reduce:animate-none text-muted-foreground" aria-hidden="true" />
                        <span className="text-sm text-muted-foreground">{t('loading')}</span>
                    </div>
                }
            >
                <ExtensionBoundary
                    id={`core.page.${activeRoute}`}
                    wrapElement
                    wrapperClassName="flex w-full flex-1 flex-col"
                    defaultComponent={Component}
                    componentProps={{}}
                />
            </Suspense>
        </RouteErrorBoundary>
    );
}
