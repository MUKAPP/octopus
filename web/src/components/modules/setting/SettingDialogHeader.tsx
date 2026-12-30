import { X } from 'lucide-react';
import { useTranslations } from 'use-intl';
import { ProgressiveBlurCard } from '@/components/common/ProgressiveBlurCard';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';

export function SettingDialogHeader({ titleId, title, onClose, disabled, compact }: {
    titleId: string;
    title: string;
    onClose: () => void;
    disabled?: boolean;
    compact?: boolean;
}) {
    const t = useTranslations('common');
    return (
        <header className={cn('sticky top-0 z-10 -mx-5 flex items-center justify-between gap-2 px-5 pt-5',
            compact ? 'mb-3 [--blur-card-bottom:-0.75rem]' : 'mb-4')}>
            <ProgressiveBlurCard />
            <h3 id={titleId} className={cn('min-w-0 truncate font-semibold text-card-foreground', compact ? 'text-sm' : 'text-base')}>
                {title}
            </h3>
            <Button type="button" variant="ghost" size="icon" onClick={onClose} disabled={disabled}
                className="text-muted-foreground hover:bg-muted hover:text-foreground" aria-label={t('close')}>
                <X className="size-4" aria-hidden="true" />
            </Button>
        </header>
    );
}
