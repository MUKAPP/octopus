import type { ReactNode } from 'react';
import { ProgressiveBlurCard } from '@/components/common/ProgressiveBlurCard';
import { MorphingDialogClose, MorphingDialogDescription, MorphingDialogTitle } from '@/components/ui/morphing-dialog';

export function PriceDialogBody({ title, subtitle, action, children }: {
    title: string;
    subtitle?: string;
    action?: ReactNode;
    children: ReactNode;
}) {
    return (
        <div className="scrollbar -mx-4 -mt-5 min-h-0 min-w-0 flex-1 scroll-pt-28 overflow-y-auto overscroll-contain px-4 pb-3 sm:-mx-6 sm:px-6">
            <MorphingDialogTitle className="sticky top-0 z-10 -mx-4 mb-4 px-4 pt-5 sm:-mx-6 sm:px-6">
                <ProgressiveBlurCard />
                <header className="grid grid-cols-[minmax(0,1fr)_auto] items-start gap-x-3 sm:grid-cols-[minmax(0,1fr)_auto_auto]">
                    <div className="min-w-0 self-center">
                        <h2 className="truncate text-2xl font-bold text-card-foreground">{title}</h2>
                        {subtitle && <p className={action ? 'mt-0.5 hidden text-xs text-muted-foreground sm:block' : 'mt-0.5 text-xs text-muted-foreground'}>{subtitle}</p>}
                    </div>
                    {action}
                    <MorphingDialogClose
                        className="relative right-0 top-0 col-start-[-2] row-start-1 shrink-0"
                        variants={{
                            initial: { opacity: 0, scale: 0.8 },
                            animate: { opacity: 1, scale: 1 },
                            exit: { opacity: 0, scale: 0.8 },
                        }}
                    />
                </header>
            </MorphingDialogTitle>
            <MorphingDialogDescription disableLayoutAnimation>{children}</MorphingDialogDescription>
        </div>
    );
}
