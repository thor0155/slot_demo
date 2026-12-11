import { useState } from 'react';
import { Link, useLocation, useNavigate } from 'react-router';
import { AsyncForm, Field, Notice } from '../components';
import { useApp } from '../context';
import { useI18n } from '../i18n';

/** Registration, then the emailed code; sign-in sends an unverified player here too. */
export default function Register() {
    const { t } = useI18n();
    const { api } = useApp();
    const navigate = useNavigate();
    const from = useLocation().state as { verify?: boolean; email?: string; password?: string } | null;
    const [email, setEmail] = useState(from?.email ?? '');
    const [password, setPassword] = useState(from?.password ?? '');
    const [nickname, setNickname] = useState('');
    const [verifying, setVerifying] = useState(!!from?.verify);
    const [code, setCode] = useState('');
    const [resent, setResent] = useState(false);

    async function register() {
        await api.auth.register(email.trim(), password, nickname.trim());
        setVerifying(true);
    }

    async function verify() {
        api.session.set(await api.auth.verify(email.trim(), password, code.trim()));
        navigate('/', { replace: true });
    }

    async function resend() {
        await api.auth.resend(email.trim());
        setResent(true);
    }

    if (verifying) {
        return (
            <section className="card narrow">
                <h1>{t('register.verifyTitle')}</h1>
                <Notice>{t('register.verifyHint', { email })}</Notice>
                {resent && <Notice kind="success">{t('register.resent')}</Notice>}
                <AsyncForm
                    submit={verify}
                    label={t('register.verify')}
                    extra={
                        <button type="button" className="link" onClick={() => void resend().catch(() => undefined)}>
                            {t('register.resend')}
                        </button>
                    }
                >
                    <Field label={t('form.code')} value={code} onChange={setCode} inputMode="numeric" autoComplete="one-time-code" />
                </AsyncForm>
            </section>
        );
    }
    return (
        <section className="card narrow">
            <h1>{t('register.title')}</h1>
            <AsyncForm submit={register} label={t('register.submit')}>
                <Field label={t('form.email')} value={email} onChange={setEmail} type="email" autoComplete="username" />
                <Field label={t('form.password')} value={password} onChange={setPassword} type="password" autoComplete="new-password" />
                <Field label={t('form.nickname')} value={nickname} onChange={setNickname} />
                <p className="hint">{t('register.hint')}</p>
            </AsyncForm>
            <p className="links">
                <Link to="/login">{t('register.haveAccount')}</Link>
            </p>
        </section>
    );
}
