import { type ReactNode, useState } from 'react';
import { Loader2 } from 'lucide-react';
import { motion, useReducedMotion } from 'motion/react';
import { useTranslations } from 'use-intl';
import { cn } from '@/lib/utils';
import { ENTRANCE_VARIANTS, REDUCED_MOTION_ENTRANCE_VARIANTS } from '@/lib/animations/fluid-transitions';

interface PageContentProps {
    isLoading: boolean;
    children: ReactNode;
    className?: string;
}

/** 首屏请求完成后整页入场一次。保留子组件订阅，筛选、刷新和分页不重置入场。 */
export function PageContent({ isLoading, children, className = 'relative flex flex-1 flex-col' }: PageContentProps) {
    const t = useTranslations('common');
    const variants = useReducedMotion() ? REDUCED_MOTION_ENTRANCE_VARIANTS : ENTRANCE_VARIANTS;
    const [entered, setEntered] = useState(!isLoading);
    if (!entered && !isLoading) setEntered(true);

    return (
        <>
            {!entered && (
                <div className="flex flex-1 items-center justify-center px-4 pb-nav-clearance md:pb-[calc(1rem+var(--safe-area-bottom))]">
                    <Loader2 className="size-8 animate-spin motion-reduce:animate-none text-muted-foreground" role="status" aria-label={t('loading')} />
                </div>
            )}
            {/* 等待时保留真实宽度和行高，避免 display:none 让虚拟列表测出零高度。 */}
            <motion.div
                className={cn('origin-top', className, !entered && 'invisible absolute inset-0 overflow-hidden')}
                variants={variants.content}
                initial="initial"
                animate={entered ? 'animate' : 'initial'}
            >
                {children}
            </motion.div>
        </>
    );
}
