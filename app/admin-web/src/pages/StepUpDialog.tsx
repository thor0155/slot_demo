import { SafetyOutlined } from '@ant-design/icons';
import { Alert, Button, Flex, Form, Input, Modal, Typography } from 'antd';
import { useEffect, useRef, useState } from 'react';
import { useServices } from '../context';
import { errorText } from '../format';

/**
 * Asks for a fresh TOTP code when a sensitive action needs one (step-up,
 * docs/04-admin-service.md#step-up). The API client opens it on
 * StepUpRequired and sends the action again once the code is right; Cancel
 * lets the action fail with that error.
 */
export default function StepUpDialog() {
    const { session } = useServices();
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
            title="Confirm with your authenticator"
            footer={null}
            onCancel={() => {
                if (!busy) close(false);
            }}
            destroyOnHidden
            data-testid="step-up"
        >
            <Typography.Paragraph type="secondary">
                This change needs a fresh code from your authenticator app. One code covers your changes of the next few minutes.
            </Typography.Paragraph>
            {/* its own name: the field ids must not clash with the form it opens over */}
            <Form name="step-up" layout="vertical" onFinish={submit} requiredMark={false}>
                <Form.Item name="code" label="Authentication code" rules={[{ required: true, pattern: /^\d{6}$/, message: 'Enter the 6 digits' }]}>
                    <Input prefix={<SafetyOutlined />} inputMode="numeric" maxLength={6} autoComplete="one-time-code" autoFocus />
                </Form.Item>
                {error !== null && <Alert type="error" showIcon title={errorText(error)} style={{ marginBottom: 16 }} />}
                <Flex justify="end" gap={8}>
                    <Button onClick={() => close(false)} disabled={busy}>
                        Cancel
                    </Button>
                    <Button type="primary" htmlType="submit" loading={busy}>
                        Confirm
                    </Button>
                </Flex>
            </Form>
        </Modal>
    );
}
