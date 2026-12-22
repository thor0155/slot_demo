import { LockOutlined, MailOutlined, SafetyOutlined } from '@ant-design/icons';
import { Alert, Button, Card, Flex, Form, Input, Steps, Typography } from 'antd';
import { QRCodeSVG } from 'qrcode.react';
import { useState } from 'react';
import type { LoginStep } from '../api/admin';
import { useServices } from '../context';
import { errorText } from '../format';
import { useI18n } from '../i18n';
import LangSwitch from './LangSwitch';

/**
 * Sign-in: email and password, then always a TOTP code. A first login (or one
 * after a reset) enrolls an authenticator first: scan the QR code, then
 * confirm with a code from it.
 */
export default function Login() {
    const { api, session } = useServices();
    const { t } = useI18n();
    const [step, setStep] = useState<LoginStep | null>(null);
    // the error, not its text: a switch of language rewrites it
    const [error, setError] = useState<unknown>(null);
    const [busy, setBusy] = useState(false);

    async function run(fn: () => Promise<void>) {
        setBusy(true);
        setError(null);
        try {
            await fn();
        } catch (err) {
            setError(err);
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
        setError(null);
    };

    return (
        <Flex className="login-page" align="center" justify="center">
            <Card className="login-card" variant="borderless" extra={<LangSwitch />}>
                <Flex vertical align="center" gap={4} style={{ marginBottom: 24 }}>
                    <div className="brand-mark">S</div>
                    <Typography.Title level={3} style={{ margin: 0 }}>
                        {t('app.name')}
                    </Typography.Title>
                    <Typography.Text type="secondary">{t('login.subtitle')}</Typography.Text>
                </Flex>
                <Steps
                    size="small"
                    current={step ? 1 : 0}
                    items={[{ title: t('login.stepPassword') }, { title: step?.enroll_required ? t('login.stepEnroll') : t('login.stepVerify') }]}
                    style={{ marginBottom: 24 }}
                />
                {error != null && <Alert type="error" title={errorText(t, error)} showIcon style={{ marginBottom: 16 }} data-testid="login-error" />}

                {!step && (
                    <Form layout="vertical" onFinish={password} requiredMark={false} size="large">
                        <Form.Item name="email" label={t('common.email')} rules={[{ required: true, type: 'email', message: t('login.emailRequired') }]}>
                            <Input prefix={<MailOutlined />} autoComplete="username" autoFocus />
                        </Form.Item>
                        <Form.Item name="password" label={t('login.password')} rules={[{ required: true, message: t('login.passwordRequired') }]}>
                            <Input.Password prefix={<LockOutlined />} autoComplete="current-password" />
                        </Form.Item>
                        <Button type="primary" htmlType="submit" block loading={busy}>
                            {t('login.continue')}
                        </Button>
                    </Form>
                )}

                {step && (
                    <Form layout="vertical" onFinish={code} requiredMark={false} size="large">
                        {step.enroll_required && (
                            <Flex vertical align="center" gap={12} style={{ marginBottom: 16 }}>
                                <Typography.Paragraph type="secondary" style={{ margin: 0, textAlign: 'center' }}>
                                    {t('login.enrollHint')}
                                </Typography.Paragraph>
                                <div className="qr" data-testid="totp-qr">
                                    <QRCodeSVG value={step.otpauth_uri!} size={168} />
                                </div>
                                <Typography.Text type="secondary">
                                    {t('login.enrollKey')}{' '}
                                    <Typography.Text code copyable data-testid="totp-secret">
                                        {step.secret}
                                    </Typography.Text>
                                </Typography.Text>
                            </Flex>
                        )}
                        {step.mfa_required && (
                            <Typography.Paragraph type="secondary">{t('login.mfaHint')}</Typography.Paragraph>
                        )}
                        <Form.Item
                            name="code"
                            label={t('common.code')}
                            rules={[{ required: true, pattern: /^\d{6}$/, message: t('common.code6') }]}
                        >
                            <Input prefix={<SafetyOutlined />} inputMode="numeric" maxLength={6} autoComplete="one-time-code" autoFocus />
                        </Form.Item>
                        <Button type="primary" htmlType="submit" block loading={busy}>
                            {step.enroll_required ? t('login.enrollSubmit') : t('login.submit')}
                        </Button>
                        <Button type="link" block onClick={restart} style={{ marginTop: 8 }}>
                            {t('login.another')}
                        </Button>
                    </Form>
                )}
            </Card>
        </Flex>
    );
}
