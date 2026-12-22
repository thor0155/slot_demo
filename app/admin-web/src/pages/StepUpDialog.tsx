import { SafetyOutlined } from '@ant-design/icons';
import { Alert, Button, Flex, Form, Input, Modal, Typography } from 'antd';
import { useEffect, useRef, useState } from 'react';
import { useServices } from '../context';
import { errorText } from '../format';
import { useI18n } from '../i18n';

/**
 * Asks for a fresh TOTP code when a sensitive action needs one (step-up,
 * docs/04-admin-service.md#step-up). The API client opens it on
 * StepUpRequired and sends the action again once the code is right; Cancel
 * lets the action fail with that error.
 */
export default function StepUpDialog() {
    const { session } = useServices();
    const { t } = useI18n();
    const [open, setOpen] = useState(false);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState<unknown>(null);
    const answer = useRef<((ok: boolean) => void) | null>(null);

    useEffect(() => {
        session.askStepUp = () =>
            new Promise<boolean>((resolve) => {
                answer.current = resolve;
                setError(null);
                setOpen(true);
            });
        return () => {
            session.askStepUp = null;
            answer.current?.(false);
            answer.current = null;
        };
    }, [session]);

    function close(ok: boolean) {
        setOpen(false);
        answer.current?.(ok);
        answer.current = null;
    }

    async function submit(v: { code: string }) {
        setBusy(true);
        setError(null);
        try {
            await session.confirmStepUp(v.code);
            close(true);
        } catch (err) {
            setError(err);
        } finally {
            setBusy(false);
        }
    }

    return (
        <Modal
            open={open}
            title={t('stepup.title')}
            footer={null}
            onCancel={() => {
                if (!busy) close(false);
            }}
            destroyOnHidden
            data-testid="step-up"
        >
            <Typography.Paragraph type="secondary">
                {t('stepup.hint')}
            </Typography.Paragraph>
            {/* its own name: the field ids must not clash with the form it opens over */}
            <Form name="step-up" layout="vertical" onFinish={submit} requiredMark={false}>
                <Form.Item name="code" label={t('common.code')} rules={[{ required: true, pattern: /^\d{6}$/, message: t('common.code6') }]}>
                    <Input prefix={<SafetyOutlined />} inputMode="numeric" maxLength={6} autoComplete="one-time-code" autoFocus />
                </Form.Item>
                {error !== null && <Alert type="error" showIcon title={errorText(t, error)} style={{ marginBottom: 16 }} />}
                <Flex justify="end" gap={8}>
                    <Button onClick={() => close(false)} disabled={busy}>
                        {t('common.cancel')}
                    </Button>
                    <Button type="primary" htmlType="submit" loading={busy}>
                        {t('common.confirm')}
                    </Button>
                </Flex>
            </Form>
        </Modal>
    );
}
