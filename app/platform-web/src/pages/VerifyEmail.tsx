import { useState } from 'react';
import { useNavigate } from 'react-router';
import { SafetyOutlined } from '@ant-design/icons';
import { Button } from 'antd';
import { AsyncForm, AuthCard, Field, Notice } from '../components';
import { useApp } from '../context';
import { useI18n } from '../i18n';

/**
 * The emailed code, after registration or a sign-in with an unverified email.
 * Verifying signs in, so it needs the password: it stays in the calling page's
 * state and never goes into the URL or the history state.
 */
export default function VerifyEmail({ email, password }: { email: string; password: string }) {
    const { t } = useI18n();
    const { api } = useApp();
    const navigate = useNavigate();
    const [code, setCode] = useState('');
    const [resent, setResent] = useState(false);

    async function verify() {
        api.session.set(await api.auth.verify(email, password, code.trim()));
        navigate('/', { replace: true });
    }

    async function resend() {
        await api.auth.resend(email);
        setResent(true);
    }

    return (
        <AuthCard title={t('register.verifyTitle')}>
            <Notice>{t('register.verifyHint', { email })}</Notice>
            {resent && <Notice kind="success">{t('register.resent')}</Notice>}
            <AsyncForm
                submit={verify}
                label={t('register.verify')}
                extra={
                    <Button type="link" onClick={() => void resend().catch(() => undefined)}>
                        {t('register.resend')}
                    </Button>
                }
            >
                <Field
                    label={t('form.code')}
                    value={code}
                    onChange={setCode}
                    inputMode="numeric"
                    autoComplete="one-time-code"
                    prefix={<SafetyOutlined aria-hidden />}
                />
            </AsyncForm>
        </AuthCard>
    );
}
