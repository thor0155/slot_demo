import { LockOutlined, MailOutlined, SafetyOutlined } from '@ant-design/icons';
import { Alert, Button, Card, Flex, Form, Input, Steps, Typography } from 'antd';
import { QRCodeSVG } from 'qrcode.react';
import { useState } from 'react';
import type { LoginStep } from '../api/admin';
import { useServices } from '../context';
import { errorText } from '../format';

/**
 * Sign-in: email and password, then always a TOTP code. A first login (or one
 * after a reset) enrolls an authenticator first: scan the QR code, then
 * confirm with a code from it.
 */
export default function Login() {
    const { api, session } = useServices();
    const [step, setStep] = useState<LoginStep | null>(null);
    const [error, setError] = useState('');
    const [busy, setBusy] = useState(false);

    async function run(fn: () => Promise<void>) {
        setBusy(true);
        setError('');
        try {
            await fn();
        } catch (err) {
            setError(errorText(err));
        } finally {
            setBusy(false);
        }
    }

    const password = (v: { email: string; password: string }) => run(async () => setStep(await api.login(v.email, v.password)));
    const code = (v: { code: string }) =>
        run(async () => {
            const s = step?.enroll_required ? await api.enroll(step.enroll_token!, v.code) : await api.loginMfa(step!.mfa_token!, v.code);
            session.started(s);
        });
    const restart = () => {
        setStep(null);
        setError('');
    };

    return (
        <Flex className="login-page" align="center" justify="center">
            <Card className="login-card" variant="borderless">
                <Flex vertical align="center" gap={4} style={{ marginBottom: 24 }}>
                    <div className="brand-mark">S</div>
                    <Typography.Title level={3} style={{ margin: 0 }}>
                        Slot Demo Admin
                    </Typography.Title>
                    <Typography.Text type="secondary">Back office sign-in</Typography.Text>
                </Flex>
                <Steps
                    size="small"
                    current={step ? 1 : 0}
                    items={[{ title: 'Password' }, { title: step?.enroll_required ? 'Set up 2FA' : 'Verify' }]}
                    style={{ marginBottom: 24 }}
                />
                {error && <Alert type="error" title={error} showIcon style={{ marginBottom: 16 }} data-testid="login-error" />}

                {!step && (
                    <Form layout="vertical" onFinish={password} requiredMark={false} size="large">
                        <Form.Item name="email" label="Email" rules={[{ required: true, type: 'email', message: 'Enter your email' }]}>
                            <Input prefix={<MailOutlined />} autoComplete="username" autoFocus />
                        </Form.Item>
                        <Form.Item name="password" label="Password" rules={[{ required: true, message: 'Enter your password' }]}>
                            <Input.Password prefix={<LockOutlined />} autoComplete="current-password" />
                        </Form.Item>
                        <Button type="primary" htmlType="submit" block loading={busy}>
                            Continue
                        </Button>
                    </Form>
                )}

                {step && (
                    <Form layout="vertical" onFinish={code} requiredMark={false} size="large">
                        {step.enroll_required && (
                            <Flex vertical align="center" gap={12} style={{ marginBottom: 16 }}>
                                <Typography.Paragraph type="secondary" style={{ margin: 0, textAlign: 'center' }}>
                                    Two-factor authentication is required. Scan this code with an authenticator app (Google
                                    Authenticator, 1Password, Authy…), then enter the 6-digit code it shows.
                                </Typography.Paragraph>
                                <div className="qr" data-testid="totp-qr">
                                    <QRCodeSVG value={step.otpauth_uri!} size={168} />
                                </div>
                                <Typography.Text type="secondary">
                                    Or enter the key by hand:{' '}
                                    <Typography.Text code copyable data-testid="totp-secret">
                                        {step.secret}
                                    </Typography.Text>
                                </Typography.Text>
                            </Flex>
                        )}
                        {step.mfa_required && (
                            <Typography.Paragraph type="secondary">Enter the 6-digit code from your authenticator app.</Typography.Paragraph>
                        )}
                        <Form.Item
                            name="code"
                            label="Authentication code"
                            rules={[{ required: true, pattern: /^\d{6}$/, message: 'Enter the 6 digits' }]}
                        >
                            <Input prefix={<SafetyOutlined />} inputMode="numeric" maxLength={6} autoComplete="one-time-code" autoFocus />
                        </Form.Item>
                        <Button type="primary" htmlType="submit" block loading={busy}>
                            {step.enroll_required ? 'Turn on 2FA and sign in' : 'Sign in'}
                        </Button>
                        <Button type="link" block onClick={restart} style={{ marginTop: 8 }}>
                            Use another account
                        </Button>
                    </Form>
                )}
            </Card>
        </Flex>
    );
}
