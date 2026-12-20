import { useState } from 'react';
import { Link, useLocation, useNavigate } from 'react-router';
import { ApiError } from '../api/errors';
import { KeyOutlined, LockOutlined, MailOutlined, SafetyOutlined } from '@ant-design/icons';
import { Button } from 'antd';
import { AsyncForm, AuthCard, Field, Notice } from '../components';
import { useApp } from '../context';
import { useI18n } from '../i18n';
import VerifyEmail from './VerifyEmail';

/**
 * Email and password, then a TOTP code when two-step verification is on, or
 * a recovery code when the authenticator is lost.
 */
export default function Login() {
    const { t } = useI18n();
    const { api, afterSignIn } = useApp();
    const navigate = useNavigate();
    const state = useLocation().state as { expired?: boolean; reset?: boolean } | null;
    const [email, setEmail] = useState('');
    const [password, setPassword] = useState('');
    const [mfaToken, setMfaToken] = useState('');
    const [code, setCode] = useState('');
    const [recovery, setRecovery] = useState(false);
    const [verifying, setVerifying] = useState(false);

    async function login() {
        try {
            const r = await api.auth.login(email.trim(), password);
            if (r.mfa_required && r.mfa_token) {
                setMfaToken(r.mfa_token);
            } else if (r.tokens) {
                api.session.set(r.tokens);
                navigate('/', { replace: true });
            }
        } catch (err) {
            // right password, unverified email: send a new code and verify here
            if (err instanceof ApiError && err.code === 'EmailNotVerified') {
                await api.auth.resend(email.trim()).catch(() => undefined);
                setVerifying(true);
                return;
            }
            throw err;
        }
    }

    async function mfa() {
        const factor = recovery ? { recovery_code: code.trim() } : { code: code.trim() };
        const pair = await api.auth.loginMfa(mfaToken, factor);
        // after a recovery code, straight to replacing the lost authenticator
        const next = recovery ? '/member/security' : '/';
        afterSignIn.current = next;
        api.session.set(pair);
        navigate(next, { replace: true });
    }

    if (verifying) {
        return <VerifyEmail email={email.trim()} password={password} />;
    }
    return (
        <AuthCard
            title={t('login.title')}
            footer={
                <>
                    <Link to="/register">{t('login.register')}</Link>
                    <Link to="/forgot">{t('login.forgot')}</Link>
                </>
            }
        >
            {state?.expired && <Notice>{t('login.expired')}</Notice>}
            {state?.reset && <Notice kind="success">{t('login.reset')}</Notice>}
            {mfaToken ? (
                <AsyncForm
                    key={recovery ? 'recovery' : 'app'}
                    submit={mfa}
                    label={t('login.mfaSubmit')}
                    block
                    extra={
                        <Button
                            type="link"
                            block
                            onClick={() => {
                                setRecovery(!recovery);
                                setCode('');
                            }}
                        >
                            {recovery ? t('login.useApp') : t('login.useRecovery')}
                        </Button>
                    }
                >
                    <Notice>{recovery ? t('login.recovery') : t('login.mfa')}</Notice>
                    {recovery ? (
                        <Field label={t('form.recoveryCode')} value={code} onChange={setCode} autoComplete="off" prefix={<KeyOutlined aria-hidden />} />
                    ) : (
                        <Field
                            label={t('form.code')}
                            value={code}
                            onChange={setCode}
                            inputMode="numeric"
                            autoComplete="one-time-code"
                            prefix={<SafetyOutlined aria-hidden />}
                        />
                    )}
                </AsyncForm>
            ) : (
                <AsyncForm submit={login} label={t('login.submit')} block>
                    <Field label={t('form.email')} value={email} onChange={setEmail} type="email" autoComplete="username" prefix={<MailOutlined aria-hidden />} />
                    <Field
                        label={t('form.password')}
                        value={password}
                        onChange={setPassword}
                        type="password"
                        autoComplete="current-password"
                        prefix={<LockOutlined aria-hidden />}
                    />
                </AsyncForm>
            )}
        </AuthCard>
    );
}
