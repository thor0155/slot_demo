import { useMutation, useQueryClient } from '@tanstack/react-query';
import { Alert, App, Form, Input, Modal, Typography } from 'antd';
import type { Member } from '../api/admin';
import { useServices } from '../context';
import { lockWhile, reasonRule } from '../dialogs';
import { errorText } from '../format';

/**
 * Ends a member's game sessions. Unlike a ban it only disconnects: the
 * member may launch the game again at once.
 */
export default function KickDialog({ member, onClose }: { member: Pick<Member, 'id' | 'email'>; onClose: () => void }) {
    const { api } = useServices();
    const { message } = App.useApp();
    const queries = useQueryClient();
    // as in the other dialogs: the message and the refresh are the
    // mutation's own and run even if the dialog is gone
    const kick = useMutation({
        mutationFn: (reason: string) => api.kickMember(member.id, reason),
        onSuccess: (r) => {
            message.success(r.sessions ? `${member.email} disconnected (${r.sessions} session${r.sessions > 1 ? 's' : ''})` : `${member.email} was not playing`);
            void queries.invalidateQueries({ queryKey: ['online'] });
            void queries.invalidateQueries({ queryKey: ['audit'] });
        },
    });
    const [form] = Form.useForm<{ reason: string }>();
    return (
        <Modal open title={`Kick ${member.email}`} okText="Kick" okButtonProps={{ danger: true }} onOk={() => form.submit()} {...lockWhile(kick.isPending, onClose)}>
            <Typography.Paragraph type="secondary">The member's game sessions end at once. They can launch the game again; ban them to keep them out.</Typography.Paragraph>
            {kick.error && <Alert type="error" showIcon message={errorText(kick.error)} style={{ marginBottom: 12 }} />}
            <Form form={form} layout="vertical" requiredMark={false} onFinish={(v) => kick.mutate(v.reason.trim(), { onSuccess: onClose })}>
                <Form.Item name="reason" label="Reason" rules={reasonRule}>
                    <Input.TextArea rows={2} maxLength={255} autoFocus />
                </Form.Item>
            </Form>
        </Modal>
    );
}
