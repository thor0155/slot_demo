import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useState } from 'react';
import { AsyncForm, Field, Notice } from '../../components';
import { useApp } from '../../context';
import { dateTime } from '../../format';
import { errorText, useI18n } from '../../i18n';

export default function Profile() {
    const { t, lang } = useI18n();
    const { api } = useApp();
    const queries = useQueryClient();
    const me = useQuery({ queryKey: ['me'], queryFn: () => api.auth.me() });
    const [nickname, setNickname] = useState<string | null>(null);
    const [saved, setSaved] = useState(false);

    if (me.isError) return <Notice kind="error">{errorText(t, me.error)}</Notice>;
    if (!me.data) return <p className="muted">{t('form.busy')}</p>;
    const u = me.data;

    async function save() {
        const user = await api.auth.updateNickname((nickname ?? u.nickname).trim());
        api.session.setUser(user);
        queries.setQueryData(['me'], user);
        setSaved(true);
    }

    return (
        <>
            <dl className="facts">
                <dt>{t('profile.email')}</dt>
                <dd>{u.email}</dd>
                <dt>{t('profile.status')}</dt>
                <dd>{u.status}</dd>
                <dt>{t('profile.twoStep')}</dt>
                <dd>{u.totp_enabled ? t('profile.on') : t('profile.off')}</dd>
                <dt>{t('profile.since')}</dt>
                <dd>{dateTime(u.created_at, lang)}</dd>
                <dt>{t('profile.lastLogin')}</dt>
                <dd>{dateTime(u.last_login_at, lang)}</dd>
            </dl>
            <AsyncForm submit={save} label={t('form.save')}>
                <Field label={t('form.nickname')} value={nickname ?? u.nickname} onChange={(v) => (setNickname(v), setSaved(false))} />
                {saved && <Notice kind="success">{t('profile.saved')}</Notice>}
            </AsyncForm>
        </>
    );
}
