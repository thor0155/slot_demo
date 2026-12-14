import { useState } from 'react';
import { Link, useNavigate } from 'react-router';
import { LockOutlined, MailOutlined, SafetyOutlined } from '@ant-design/icons';
import { AsyncForm, AuthCard, Field, Notice } from '../components';
import { useApp } from '../context';
import { useI18n } from '../i18n';

/** A code by email, then the code and a new password. */
export default function Forgot() {
    const { t } = useI18n();
    const { api } = useApp();
    const navigate = useNavigate();
    const [email, setEmail] = useState('');
    const [sent, setSent] = useState(false);
    const [code, setCode] = useState('');
    const [password, setPassword] = useState('');

    async function send() {
        await api.auth.forgotPassword(email.trim());
        setSent(true);
    }

    async function reset() {
        await api.auth.resetPassword(email.trim(), code.trim(), password);
        navigate('/login', { replace: true, state: { reset: true } });
    }

    return (
        <AuthCard title={t('forgot.title')} footer={<Link to="/login">{t('forgot.back')}</Link>}>
            {sent ? (
                <AsyncForm submit={reset} label={t('forgot.submit')} block>
                    <Notice kind="success">{t('forgot.sent')}</Notice>
                    <Field
                        label={t('form.code')}
                        value={code}
                        onChange={setCode}
                        inputMode="numeric"
                        autoComplete="one-time-code"
                        prefix={<SafetyOutlined aria-hidden />}
                    />
                    <Field
                        label={t('form.newPassword')}
                        value={password}
                        onChange={setPassword}
                        type="password"
                        autoComplete="new-password"
                        prefix={<LockOutlined aria-hidden />}
                    />
                </AsyncForm>
            ) : (
                <AsyncForm submit={send} label={t('forgot.send')} block>
                    <Field label={t('form.email')} value={email} onChange={setEmail} type="email" autoComplete="username" prefix={<MailOutlined aria-hidden />} />
                </AsyncForm>
            )}
        </AuthCard>
    );
}
