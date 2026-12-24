import { useState } from 'react';
import { Link, useLocation, useNavigate } from 'react-router';
import { ApiError } from '../api/errors';
import { KeyOutlined, LockOutlined, MailOutlined, SafetyOutlined } from '@ant-design/icons';
import { Button, Typography } from 'antd';
import { AsyncForm, AuthCard, Field, Notice } from '../components';
import { useApp } from '../context';
import { dateTime } from '../format';
import { useI18n } from '../i18n';
import VerifyEmail from './VerifyEmail';

/** The second step: the app's code, a recovery code, or (with neither) asking to turn it off. */
type Step = 'app' | 'recovery' | 'reset';

/**
 * Email and password, then a TOTP code when two-step verification is on, or
 * a recovery code when the authenticator is lost. With neither, the player
 * asks to turn two-step verification off: it takes effect after a 72-hour
 * wait, at the first sign-in after it, which then needs no second step.
 */
export default function Login() {
    const { t, lang } = useI18n();
    const { api, afterSignIn } = useApp();
    const navigate = useNavigate();
    const state = useLocation().state as { expired?: boolean; reset?: boolean; next?: string } | null;
    // where signing in goes: a game the visitor pressed Play on, or the lobby
    const home = state?.next?.startsWith('/play/') ? state.next : '/';
    const [email, setEmail] = useState('');
    const [password, setPassword] = useState('');
    const [mfaToken, setMfaToken] = useState('');
    const [code, setCode] = useState('');
    const [step, setStep] = useState<Step>('app');
    const recovery = step === 'recovery';
    // when a request to turn two-step verification off takes effect
    const [resetDue, setResetDue] = useState<string | undefined>();
    const [verifying, setVerifying] = useState(false);

    async function login() {
        try {
            const r = await api.auth.login(email.trim(), password);
            if (r.mfa_required && r.mfa_token) {
                setMfaToken(r.mfa_token);
                setResetDue(r.totp_reset_due_at);
            } else if (r.tokens && r.totp_reset) {
                // the request came due: straight to turning it on again
                afterSignIn.current = '/member/security';
                api.session.set(r.tokens);
                navigate('/member/security', { replace: true, state: { totpReset: true } });
            } else if (r.tokens) {
                api.session.set(r.tokens);
                navigate(home, { replace: true });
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
        const next = recovery ? '/member/security' : home;
        afterSignIn.current = next;
        api.session.set(pair);
        navigate(next, { replace: true });
    }

    async function requestReset() {
        setResetDue((await api.auth.requestTotpReset(mfaToken)).due_at);
    }

    function switchTo(next: Step) {
        setStep(next);
        setCode('');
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
            {mfaToken && resetDue && <Notice kind="info">{t('login.resetPending', { due: dateTime(resetDue, lang) })}</Notice>}
            {mfaToken && step === 'reset' ? (
                <AsyncForm
                    key="reset"
                    submit={requestReset}
                    label={t('login.resetSubmit')}
                    block
                    extra={
                        <Button type="link" block onClick={() => switchTo('app')}>
                            {t('login.useApp')}
                        </Button>
                    }
                >
                    <Typography.Paragraph>{t('login.resetExplain')}</Typography.Paragraph>
                </AsyncForm>
            ) : mfaToken ? (
                <AsyncForm
                    key={step}
                    submit={mfa}
                    label={t('login.mfaSubmit')}
                    block
                    extra={
                        <>
                            <Button type="link" block onClick={() => switchTo(recovery ? 'app' : 'recovery')}>
                                {recovery ? t('login.useApp') : t('login.useRecovery')}
                            </Button>
                            {recovery && !resetDue && (
                                <Button type="link" block onClick={() => switchTo('reset')}>
                                    {t('login.noCodes')}
                                </Button>
                            )}
                        </>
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
