import { toast as sonnerToast } from 'sonner';
import { CircleCheck, CircleX, AlertTriangle, Info, Loader2 } from 'lucide-react';

type ToastOptions = {
    description?: string;
    duration?: number;
};

const icons = {
    success: <CircleCheck className="size-4 text-emerald-600 dark:text-emerald-400" />,
    error: <CircleX className="size-4 text-destructive" />,
    warning: <AlertTriangle className="size-4 text-amber-600 dark:text-amber-400" />,
    info: <Info className="size-4 text-sky-600 dark:text-sky-400" />,
    loading: <Loader2 className="size-4 text-muted-foreground animate-spin motion-reduce:animate-none" />,
};

export const toast = {
    success: (message: string, options?: ToastOptions) => {
        sonnerToast(message, {
            icon: icons.success,
            position: 'top-left',
            ...options,
        });
    },
    error: (message: string, options?: ToastOptions) => {
        sonnerToast(message, {
            icon: icons.error,
            position: 'top-left',
            ...options,
        });
    },
    warning: (message: string, options?: ToastOptions) => {
        sonnerToast(message, {
            icon: icons.warning,
            position: 'top-left',
            ...options,
        });
    },
    info: (message: string, options?: ToastOptions) => {
        sonnerToast(message, {
            icon: icons.info,
            position: 'top-left',
            ...options,
        });
    },
    loading: (message: string, options?: ToastOptions) => {
        return sonnerToast(message, {
            icon: icons.loading,
            duration: Infinity,
            position: 'top-left',
            ...options,
        });
    },
    dismiss: sonnerToast.dismiss,
};
