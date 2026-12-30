import type { GroupItem } from '@/api/group';
import { useMorphingDialog } from '@/components/ui/morphing-dialog-context';
import { useCreateGroup } from '@/api/group';
import { useTranslations } from 'use-intl';
import { GroupEditor } from './Editor';
import { toast } from '@/components/common/Toast';

export function CreateDialogContent() {
    const { setIsOpen } = useMorphingDialog();
    const createGroup = useCreateGroup();
    const t = useTranslations('group');

    return (
        <div className="flex h-full max-h-full min-h-0 min-w-0 w-full flex-col md:max-w-4xl">
            <GroupEditor
                title={t('create.title')}
                submitText={t('create.submit')}
                submittingText={t('create.submitting')}
                isSubmitting={createGroup.isPending}
                onCancel={() => setIsOpen(false)}
                onSubmit={({ name, match_regex, mode, first_token_time_out, session_keep_time, members }) => {
                    const items: GroupItem[] = members.map((member, index) => ({
                        channel_id: member.channel_id,
                        model_name: member.name,
                        priority: index + 1,
                        weight: member.weight ?? 1,
                    }));

                    createGroup.mutate(
                        { name, mode, match_regex: match_regex ?? '', first_token_time_out: first_token_time_out ?? 0, session_keep_time: session_keep_time ?? 0, items },
                        {
                            onSuccess: () => setIsOpen(false),
                            onError: (error) => toast.error(t('toast.createFailed'), { description: error.message }),
                        }
                    );
                }}
            />
        </div>
    );
}
