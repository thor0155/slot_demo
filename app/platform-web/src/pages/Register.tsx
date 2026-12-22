import { useState } from 'react';
import { Link } from 'react-router';
import { LockOutlined, MailOutlined, SmileOutlined } from '@ant-design/icons';
import { Typography } from 'antd';
import { AsyncForm, AuthCard, Field } from '../components';
import { useApp } from '../context';
import { useI18n } from '../i18n';
import VerifyEmail from './VerifyEmail';

/** Registration, then the emailed code. */
export default function Register() {
    const { t, lang } = useI18n();
    const { api } = useApp();
    const [email, setEmail] = useState('');
    const [password, setPassword] = useState('');
    const [nickname, setNickname] = useState('');
    const [verifying, setVerifying] = useState(false);

    async function register() {
        await api.auth.register(email.trim(), password, nickname.trim(), lang);
        setVerifying(true);
    }

    if (verifying) {
        return <VerifyEmail email={email.trim()} password={password} />;
    }
    return (
        <AuthCard title={t('register.title')} footer={<Link to="/login">{t('register.haveAccount')}</Link>}>
            <AsyncForm submit={register} label={t('register.submit')} block>
                <Field label={t('form.email')} value={email} onChange={setEmail} type="email" autoComplete="username" prefix={<MailOutlined aria-hidden />} />
                <Field
                    label={t('form.password')}
                    value={password}
                    onChange={setPassword}
                    type="password"
                    autoComplete="new-password"
                    prefix={<LockOutlined aria-hidden />}
                />
                <Field label={t('form.nickname')} value={nickname} onChange={setNickname} prefix={<SmileOutlined aria-hidden />} />
                <Typography.Paragraph type="secondary">{t('register.hint')}</Typography.Paragraph>
            </AsyncForm>
        </AuthCard>
    );
}
