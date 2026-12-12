import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useState } from 'react';
import type { TotpSetup } from '../../api/auth';
import { AsyncForm, Field, Notice } from '../../components';
import { useApp } from '../../context';
import { errorText, useI18n } from '../../i18n';

/** The key in groups of four, for typing into an authenticator app. */
export function groupKey(secret: string): string {
    return secret.replace(/(.{4})/g, '$1 ').trim();
}

export default function Security() {
    const { t } = useI18n();
    const { api } = useApp();
    const queries = useQueryClient();
    const me = useQuery({ queryKey: ['me'], queryFn: () => api.auth.me() });

    const [oldPassword, setOld] = useState('');
    const [newPassword, setNew] = useState('');
    const [changed, setChanged] = useState(false);
    const [setup, setSetup] = useState<TotpSetup | null>(null);
    const [code, setCode] = useState('');
    const [setupError, setSetupError] = useState<unknown>(null);

    if (me.isError) return <Notice kind="error">{errorText(t, me.error)}</Notice>;
    if (!me.data) return <p className="muted">{t('form.busy')}</p>;
    const enabled = me.data.totp_enabled;

    async function changePassword() {
        // every other session is signed out; this one continues with the new pair
        api.session.set(await api.auth.changePassword(oldPassword, newPassword));
        setOld('');
        setNew('');
        setChanged(true);
    }

    async function startSetup() {
        setSetupError(null);
        try {
            setSetup(await api.auth.totpSetup());
        } catch (err) {
            setSetupError(err);
        }
    }

    async function toggle() {
        const user = enabled ? await api.auth.totpDisable(code.trim()) : await api.auth.totpEnable(code.trim());
        api.session.setUser(user);
        queries.setQueryData(['me'], user);
        setSetup(null);
        setCode('');
    }

    return (
        <>
            <h2>{t('security.password')}</h2>
            <AsyncForm submit={changePassword} label={t('form.save')}>
                <p className="hint">{t('security.passwordHint')}</p>
                <Field label={t('form.oldPassword')} value={oldPassword} onChange={setOld} type="password" autoComplete="current-password" />
                <Field label={t('form.newPassword')} value={newPassword} onChange={setNew} type="password" autoComplete="new-password" />
                {changed && <Notice kind="success">{t('security.passwordDone')}</Notice>}
            </AsyncForm>

            <h2>{t('security.totp')}</h2>
            <Notice>{enabled ? t('security.totpOn') : t('security.totpOff')}</Notice>
            {enabled || setup ? (
                <AsyncForm submit={toggle} label={enabled ? t('security.disable') : t('security.enable')}>
                    {setup && !enabled && (
                        <>
                            <p className="hint">{t('security.key')}</p>
                            <code className="key" data-testid="totp-key">
                                {groupKey(setup.secret)}
                            </code>
                        </>
                    )}
                    {enabled && <p className="hint">{t('security.disableHint')}</p>}
                    <Field label={t('form.code')} value={code} onChange={setCode} inputMode="numeric" autoComplete="one-time-code" />
                </AsyncForm>
            ) : (
                <div className="actions">
                    <button type="button" onClick={startSetup}>
                        {t('security.setup')}
                    </button>
                </div>
            )}
            {setupError !== null && <Notice kind="error">{errorText(t, setupError)}</Notice>}
        </>
    );
}
