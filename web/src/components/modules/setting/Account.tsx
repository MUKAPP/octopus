import { useId, useState } from 'react';
import { useTranslations } from 'use-intl';
import { User, KeyRound, Lock, LogOut, Eye, EyeOff, Pencil, Check, X, Loader2 } from 'lucide-react';
import { motion, AnimatePresence, useReducedMotion } from 'motion/react';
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
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { MorphingDialogOverlayLayer } from '@/components/ui/morphing-dialog';
import { useChangeUsername, useChangePassword, useAuth } from '@/api/user';
import { toast } from '@/components/common/Toast';
import { SPRING } from '@/lib/animations/fluid-transitions';

/** 密码输入框，附带显示/隐藏切换 */
function PasswordInput({
    value,
    onChange,
    placeholder,
    disabled,
}: {
    value: string;
    onChange: (value: string) => void;
    placeholder: string;
    disabled: boolean;
}) {
    const tCommon = useTranslations('common');
    const [visible, setVisible] = useState(false);

    return (
        <div className="relative">
            <Input
                type={visible ? 'text' : 'password'}
                value={value}
                onChange={(e) => onChange(e.target.value)}
                placeholder={placeholder}
                aria-label={placeholder}
                className="h-9 text-base sm:text-sm rounded-xl pr-10"
                disabled={disabled}
            />
            <button
                type="button"
                onClick={() => setVisible(!visible)}
                aria-label={visible ? tCommon('hidePassword') : tCommon('showPassword')}
                aria-pressed={visible}
                className="focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring absolute right-3 top-1/2 -translate-y-1/2 text-muted-foreground transition-colors motion-reduce:transition-none hover:text-foreground"
            >
                {visible ? <EyeOff className="size-4" /> : <Eye className="size-4" />}
            </button>
        </div>
    );
}

/** 修改用户名的弹出表单，成功后延迟登出 */
function UsernameForm({ onClose }: { onClose: () => void }) {
    const t = useTranslations('setting');
    const tCommon = useTranslations('common');
    const shouldReduceMotion = useReducedMotion() ?? false;
    const titleId = useId();
    const { logout } = useAuth();
    const changeUsername = useChangeUsername();
    const [newUsername, setNewUsername] = useState('');

    const handleSubmit = (e: React.FormEvent) => {
        e.preventDefault();
        if (!newUsername.trim()) {
            toast.error(t('account.username.empty'));
            return;
        }

        changeUsername.mutate(
            { newUsername: newUsername.trim() },
            {
                onSuccess: () => {
                    toast.success(t('account.username.success'));
                    onClose();
                    setTimeout(() => logout(), 1000);
                },
                onError: () => toast.error(t('account.username.failed')),
            }
        );
    };

    return (
        <MorphingDialogOverlayLayer
            layoutId={shouldReduceMotion ? undefined : 'account-username'}
            transition={SPRING.morph}
            ariaLabelledBy={titleId}
            onClose={() => { if (!changeUsername.isPending) onClose(); }}
            panelClassName="w-[min(420px,calc(100vw-2rem))] p-5"
        >
            <div className="mb-4 flex items-center justify-between gap-2">
                <h3 id={titleId} className="text-base font-semibold text-card-foreground">
                    {t('account.username.label')}
                </h3>
                <button
                    type="button"
                    onClick={onClose}
                    disabled={changeUsername.isPending}
                    aria-label={tCommon('close')}
                    className="focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring inline-flex size-9 items-center justify-center rounded-xl text-muted-foreground transition-colors motion-reduce:transition-none hover:bg-muted hover:text-foreground disabled:opacity-50"
                >
                    <X className="size-4" aria-hidden="true" />
                </button>
            </div>
            <form onSubmit={handleSubmit} className="grid gap-3">
                <Input
                    type="text"
                    value={newUsername}
                    onChange={(e) => setNewUsername(e.target.value)}
                    placeholder={t('account.username.placeholder')}
                    aria-label={t('account.username.placeholder')}
                    className="text-base sm:text-sm"
                    disabled={changeUsername.isPending}
                />

                <div className="flex gap-2 pt-1">
                    <Button
                        type="button"
                        variant="secondary"
                        onClick={onClose}
                        disabled={changeUsername.isPending}
                        className="flex-1"
                    >
                        <X className="size-4" aria-hidden="true" />
                        {t('account.cancel')}
                    </Button>
                    <Button
                        type="submit"
                        disabled={changeUsername.isPending || !newUsername.trim()}
                        className="flex-1"
                    >
                        {changeUsername.isPending ? <Loader2 className="size-4 animate-spin motion-reduce:animate-none" aria-hidden="true" /> : <Check className="size-4" aria-hidden="true" />}
                        {changeUsername.isPending ? t('account.saving') : t('account.save')}
                    </Button>
                </div>
            </form>
        </MorphingDialogOverlayLayer>
    );
}

/** 修改密码的弹出表单，成功后延迟登出 */
function PasswordForm({ onClose }: { onClose: () => void }) {
    const t = useTranslations('setting');
    const tCommon = useTranslations('common');
    const shouldReduceMotion = useReducedMotion() ?? false;
    const titleId = useId();
    const { logout } = useAuth();
    const changePassword = useChangePassword();
    const [oldPassword, setOldPassword] = useState('');
    const [newPassword, setNewPassword] = useState('');
    const [confirmPassword, setConfirmPassword] = useState('');

    const handleSubmit = (e: React.FormEvent) => {
        e.preventDefault();
        if (!oldPassword) {
            toast.error(t('account.password.oldEmpty'));
            return;
        }
        if (!newPassword) {
            toast.error(t('account.password.newEmpty'));
            return;
        }
        if (newPassword !== confirmPassword) {
            toast.error(t('account.password.mismatch'));
            return;
        }
        if (newPassword.length < 6) {
            toast.error(t('account.password.tooShort'));
            return;
        }

        changePassword.mutate(
            { oldPassword, newPassword },
            {
                onSuccess: () => {
                    toast.success(t('account.password.success'));
                    onClose();
                    setTimeout(() => logout(), 1000);
                },
                onError: () => toast.error(t('account.password.failed')),
            }
        );
    };

    return (
        <MorphingDialogOverlayLayer
            layoutId={shouldReduceMotion ? undefined : 'account-password'}
            transition={SPRING.morph}
            ariaLabelledBy={titleId}
            onClose={() => { if (!changePassword.isPending) onClose(); }}
            panelClassName="w-[min(420px,calc(100vw-2rem))] p-5"
        >
            <div className="mb-4 flex items-center justify-between gap-2">
                <h3 id={titleId} className="text-base font-semibold text-card-foreground">
                    {t('account.password.label')}
                </h3>
                <button
                    type="button"
                    onClick={onClose}
                    disabled={changePassword.isPending}
                    aria-label={tCommon('close')}
                    className="focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring inline-flex size-9 items-center justify-center rounded-xl text-muted-foreground transition-colors motion-reduce:transition-none hover:bg-muted hover:text-foreground disabled:opacity-50"
                >
                    <X className="size-4" aria-hidden="true" />
                </button>
            </div>
            <form onSubmit={handleSubmit} className="grid gap-3">
                <PasswordInput
                    value={oldPassword}
                    onChange={setOldPassword}
                    placeholder={t('account.password.oldPlaceholder')}
                    disabled={changePassword.isPending}
                />
                <PasswordInput
                    value={newPassword}
                    onChange={setNewPassword}
                    placeholder={t('account.password.newPlaceholder')}
                    disabled={changePassword.isPending}
                />
                <PasswordInput
                    value={confirmPassword}
                    onChange={setConfirmPassword}
                    placeholder={t('account.password.confirmPlaceholder')}
                    disabled={changePassword.isPending}
                />

                <div className="flex gap-2 pt-1">
                    <Button
                        type="button"
                        variant="secondary"
                        onClick={onClose}
                        disabled={changePassword.isPending}
                        className="flex-1"
                    >
                        <X className="size-4" aria-hidden="true" />
                        {t('account.cancel')}
                    </Button>
                    <Button
                        type="submit"
                        disabled={changePassword.isPending || !oldPassword || !newPassword || !confirmPassword}
                        className="flex-1"
                    >
                        {changePassword.isPending ? <Loader2 className="size-4 animate-spin motion-reduce:animate-none" aria-hidden="true" /> : <Check className="size-4" aria-hidden="true" />}
                        {changePassword.isPending ? t('account.saving') : t('account.password.change')}
                    </Button>
                </div>
            </form>
        </MorphingDialogOverlayLayer>
    );
}

export function SettingAccount() {
    const t = useTranslations('setting');
    const { logout } = useAuth();
    const shouldReduceMotion = useReducedMotion() ?? false;
    // 当前展开的表单, 为空时仅显示三行入口
    const [editing, setEditing] = useState<'username' | 'password' | null>(null);

    return (
        <div className="rounded-3xl border border-border bg-card p-6 space-y-5 relative">
            <h2 className="text-lg font-bold text-card-foreground flex items-center gap-2">
                <User className="h-5 w-5" />
                {t('account.title')}
            </h2>

            <AnimatePresence>
                {editing === 'username' && <UsernameForm onClose={() => setEditing(null)} />}
            </AnimatePresence>

            <AnimatePresence>
                {editing === 'password' && <PasswordForm onClose={() => setEditing(null)} />}
            </AnimatePresence>

            {/* 修改用户名 */}
            <div className="flex items-center justify-between gap-4">
                <div className="flex items-center gap-3">
                    <KeyRound className="h-5 w-5 text-muted-foreground" />
                    <span className="text-sm font-medium">{t('account.username.label')}</span>
                </div>
                {editing === 'username' ? (
                    <div aria-hidden="true" className="size-8 shrink-0 invisible pointer-events-none" />
                ) : (
                    <motion.button
                        type="button"
                        layoutId={shouldReduceMotion ? undefined : 'account-username'}
                        layoutDependency={false}
                        transition={SPRING.morph}
                        onClick={() => setEditing('username')}
                        disabled={editing !== null}
                        aria-label={t('account.username.label')}
                        className="focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring flex size-8 items-center justify-center rounded-lg bg-muted/60 text-muted-foreground transition-colors motion-reduce:transition-none hover:bg-muted hover:text-foreground disabled:opacity-50"
                    >
                        <Pencil className="size-4" />
                    </motion.button>
                )}
            </div>

            {/* 修改密码 */}
            <div className="flex items-center justify-between gap-4">
                <div className="flex items-center gap-3">
                    <Lock className="h-5 w-5 text-muted-foreground" />
                    <span className="text-sm font-medium">{t('account.password.label')}</span>
                </div>
                {editing === 'password' ? (
                    <div aria-hidden="true" className="size-8 shrink-0 invisible pointer-events-none" />
                ) : (
                    <motion.button
                        type="button"
                        layoutId={shouldReduceMotion ? undefined : 'account-password'}
                        layoutDependency={false}
                        transition={SPRING.morph}
                        onClick={() => setEditing('password')}
                        disabled={editing !== null}
                        aria-label={t('account.password.label')}
                        className="focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring flex size-8 items-center justify-center rounded-lg bg-muted/60 text-muted-foreground transition-colors motion-reduce:transition-none hover:bg-muted hover:text-foreground disabled:opacity-50"
                    >
                        <Pencil className="size-4" />
                    </motion.button>
                )}
            </div>

            {/* 退出登录 */}
            <div className="flex items-center justify-between gap-4 border-t border-border/60 pt-4">
                <div className="flex items-center gap-3">
                    <LogOut className="h-5 w-5 text-muted-foreground" aria-hidden="true" />
                    <span className="text-sm font-medium">{t('account.logout.label')}</span>
                </div>
                <AlertDialog>
                    <AlertDialogTrigger asChild>
                        <Button variant="outline" size="sm" className="text-destructive hover:bg-destructive/10 hover:text-destructive">
                            {t('account.logout.button')}
                        </Button>
                    </AlertDialogTrigger>
                    <AlertDialogContent>
                        <AlertDialogHeader>
                            <AlertDialogTitle>{t('account.logout.confirmTitle')}</AlertDialogTitle>
                            <AlertDialogDescription>{t('account.logout.confirmDescription')}</AlertDialogDescription>
                        </AlertDialogHeader>
                        <AlertDialogFooter>
                            <AlertDialogCancel>{t('account.cancel')}</AlertDialogCancel>
                            <AlertDialogAction variant="destructive" onClick={logout}>
                                {t('account.logout.confirm')}
                            </AlertDialogAction>
                        </AlertDialogFooter>
                    </AlertDialogContent>
                </AlertDialog>
            </div>
        </div>
    );
}
