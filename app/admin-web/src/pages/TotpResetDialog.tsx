import { useMutation, useQueryClient } from '@tanstack/react-query';
import { Alert, App, Form, Input, Modal, Typography } from 'antd';
import { useState } from 'react';
import type { Member } from '../api/admin';
import { useServices } from '../context';
import { lockWhile, newKey, reasonRule } from '../dialogs';
import { errorText } from '../format';

/**
 * Turns a member's two-step verification off: for a member who lost the
 * authenticator and every recovery code, once the admin has checked who is
 * asking (docs/04-admin-service.md#player-totp-reset). It needs a
 * fresh code of the admin's own (step-up), asked for by the API client.
 */
export default function TotpResetDialog({ member, onClose }: { member: Pick<Member, 'id' | 'email'>; onClose: () => void }) {
    const { api } = useServices();
    const { message } = App.useApp();
    const queries = useQueryClient();
    // one key for the dialog: a retry after an error (the answer lost, say)
    // finds the reset it made rather than TOTP off
    const [key] = useState(newKey);
    // as in the other dialogs: the message and the refresh are the
    // mutation's own and run even if the dialog is gone
    const reset = useMutation({
        mutationFn: (reason: string) => api.resetMemberTotp(member.id, reason, key),
        onSuccess: () => {
            message.success(`2FA of ${member.email} turned off`);
            void queries.invalidateQueries({ queryKey: ['member', member.id] });
            void queries.invalidateQueries({ queryKey: ['audit'] });
        },
    });
    const [form] = Form.useForm<{ reason: string }>();
    return (
        <Modal
            open
            title={`Reset 2FA of ${member.email}`}
            okText="Turn 2FA off"
            okButtonProps={{ danger: true }}
            onOk={() => form.submit()}
            {...lockWhile(reset.isPending, onClose)}
        >
            <Typography.Paragraph type="secondary">
                Only for a member who lost the authenticator app and every recovery code. Check who is asking first: the request should come from the
                account's email, and the member should know details only they would (recent top-ups, when they joined).
            </Typography.Paragraph>
            <Typography.Paragraph type="secondary">
                Two-step verification and the recovery codes are removed, every session of the member ends, and the member is mailed. They sign in
                with the password and can turn it on again.
            </Typography.Paragraph>
            {reset.error && <Alert type="error" showIcon title={errorText(reset.error)} style={{ marginBottom: 12 }} />}
            <Form form={form} layout="vertical" requiredMark={false} onFinish={(v) => reset.mutate(v.reason.trim(), { onSuccess: onClose })}>
                <Form.Item name="reason" label="Reason" extra="How you checked who is asking: it goes to the audit log" rules={reasonRule}>
                    <Input.TextArea rows={2} maxLength={255} autoFocus />
                </Form.Item>
            </Form>
        </Modal>
    );
}
