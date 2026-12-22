import { useMutation, useQueryClient } from '@tanstack/react-query';
import { Alert, App, Form, Input, Modal, Typography } from 'antd';
import type { Member } from '../api/admin';
import { useServices } from '../context';
import { lockWhile, reasonRule } from '../dialogs';
import { errorText } from '../format';
import { useI18n } from '../i18n';

/**
 * Ends a member's game sessions. Unlike a ban it only disconnects: the
 * member may launch the game again at once.
 */
export default function KickDialog({ member, onClose }: { member: Pick<Member, 'id' | 'email'>; onClose: () => void }) {
    const { api } = useServices();
    const { t } = useI18n();
    const { message } = App.useApp();
    const queries = useQueryClient();
    // as in the other dialogs: the message and the refresh are the
    // mutation's own and run even if the dialog is gone
    const kick = useMutation({
        mutationFn: (reason: string) => api.kickMember(member.id, reason),
        onSuccess: (r) => {
            message.success(r.sessions ? t('kick.done', { email: member.email, n: r.sessions }) : t('kick.notPlaying', { email: member.email }));
            void queries.invalidateQueries({ queryKey: ['online'] });
            void queries.invalidateQueries({ queryKey: ['audit'] });
        },
    });
    const [form] = Form.useForm<{ reason: string }>();
    return (
        <Modal open title={t('kick.title', { email: member.email })} okText={t('kick.ok')} okButtonProps={{ danger: true }} onOk={() => form.submit()} {...lockWhile(kick.isPending, onClose)}>
            <Typography.Paragraph type="secondary">{t('kick.hint')}</Typography.Paragraph>
            {kick.error && <Alert type="error" showIcon title={errorText(t, kick.error)} style={{ marginBottom: 12 }} />}
            <Form form={form} layout="vertical" requiredMark={false} onFinish={(v) => kick.mutate(v.reason.trim(), { onSuccess: onClose })}>
                <Form.Item name="reason" label={t('common.reason')} rules={reasonRule(t)}>
                    <Input.TextArea rows={2} maxLength={255} autoFocus />
                </Form.Item>
            </Form>
        </Modal>
    );
}
