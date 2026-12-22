import { useMutation, useQueryClient } from '@tanstack/react-query';
import { Alert, App, Form, Input, Modal, Typography } from 'antd';
import { useState } from 'react';
import type { Member } from '../api/admin';
import { useServices } from '../context';
import { lockWhile, newKey, reasonRule } from '../dialogs';
import { errorText } from '../format';
import { useI18n } from '../i18n';

/**
 * Turns a member's two-step verification off: for a member who lost the
 * authenticator and every recovery code, once the admin has checked who is
 * asking (docs/04-admin-service.md#player-totp-reset). It needs a
 * fresh code of the admin's own (step-up), asked for by the API client.
 */
export default function TotpResetDialog({ member, onClose }: { member: Pick<Member, 'id' | 'email'>; onClose: () => void }) {
    const { api } = useServices();
    const { t } = useI18n();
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
            message.success(t('totp.done', { email: member.email }));
            void queries.invalidateQueries({ queryKey: ['member', member.id] });
            void queries.invalidateQueries({ queryKey: ['audit'] });
        },
    });
    const [form] = Form.useForm<{ reason: string }>();
    return (
        <Modal
            open
            title={t('totp.title', { email: member.email })}
            okText={t('totp.ok')}
            okButtonProps={{ danger: true }}
            onOk={() => form.submit()}
            {...lockWhile(reset.isPending, onClose)}
        >
            <Typography.Paragraph type="secondary">
                {t('totp.hint1')}
            </Typography.Paragraph>
            <Typography.Paragraph type="secondary">
                {t('totp.hint2')}
            </Typography.Paragraph>
            {reset.error && <Alert type="error" showIcon title={errorText(t, reset.error)} style={{ marginBottom: 12 }} />}
            <Form form={form} layout="vertical" requiredMark={false} onFinish={(v) => reset.mutate(v.reason.trim(), { onSuccess: onClose })}>
                <Form.Item name="reason" label={t('common.reason')} extra={t('totp.reasonHint')} rules={reasonRule(t)}>
                    <Input.TextArea rows={2} maxLength={255} autoFocus />
                </Form.Item>
            </Form>
        </Modal>
    );
}
