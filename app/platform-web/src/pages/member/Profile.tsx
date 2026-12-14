import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Descriptions, Divider, Skeleton, Tag } from 'antd';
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
    if (!me.data) return <Skeleton active />;
    const u = me.data;

    async function save() {
        const user = await api.auth.updateNickname((nickname ?? u.nickname).trim());
        api.session.setUser(user);
        queries.setQueryData(['me'], user);
        setSaved(true);
    }

    return (
        <>
            <Descriptions column={{ xs: 1, md: 2 }} bordered size="middle">
                <Descriptions.Item label={t('profile.email')}>{u.email}</Descriptions.Item>
                <Descriptions.Item label={t('profile.status')}>
                    <Tag color={u.status === 'active' ? 'green' : 'default'}>{u.status}</Tag>
                </Descriptions.Item>
                <Descriptions.Item label={t('profile.twoStep')}>
                    <Tag color={u.totp_enabled ? 'green' : 'default'}>{u.totp_enabled ? t('profile.on') : t('profile.off')}</Tag>
                </Descriptions.Item>
                <Descriptions.Item label={t('profile.since')}>{dateTime(u.created_at, lang)}</Descriptions.Item>
                <Descriptions.Item label={t('profile.lastLogin')}>{dateTime(u.last_login_at, lang)}</Descriptions.Item>
            </Descriptions>
            <Divider />
            <div style={{ maxWidth: 420 }}>
                <AsyncForm submit={save} label={t('form.save')}>
                    <Field label={t('form.nickname')} value={nickname ?? u.nickname} onChange={(v) => (setNickname(v), setSaved(false))} />
                    {saved && <Notice kind="success">{t('profile.saved')}</Notice>}
                </AsyncForm>
            </div>
        </>
    );
}
