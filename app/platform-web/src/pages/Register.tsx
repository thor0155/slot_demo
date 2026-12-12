import { useState } from 'react';
import { Link } from 'react-router';
import { AsyncForm, Field } from '../components';
import { useApp } from '../context';
import { useI18n } from '../i18n';
import VerifyEmail from './VerifyEmail';

/** Registration, then the emailed code. */
export default function Register() {
    const { t } = useI18n();
    const { api } = useApp();
    const [email, setEmail] = useState('');
    const [password, setPassword] = useState('');
    const [nickname, setNickname] = useState('');
    const [verifying, setVerifying] = useState(false);

    async function register() {
        await api.auth.register(email.trim(), password, nickname.trim());
        setVerifying(true);
    }

    if (verifying) {
        return <VerifyEmail email={email.trim()} password={password} />;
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
