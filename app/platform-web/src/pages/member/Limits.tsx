import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useEffect, useState } from 'react';
import type { LimitPeriod, OwnLimits } from '../../api/payment';
import { AsyncForm, Field, Notice } from '../../components';
import { useApp } from '../../context';
import { dateTime } from '../../format';
import { errorText, useI18n, type MessageKey } from '../../i18n';

const periods: LimitPeriod[] = ['daily', 'weekly', 'monthly'];
const empty: Record<LimitPeriod, string> = { daily: '', weekly: '', monthly: '' };

const twd = (n: number) => `NT$ ${n.toLocaleString('en-US')}`;

/**
 * The player's deposit limits (docs/03-payment.md#deposit-limits): what each
 * window has used, and their own limits below the platform's. A lower limit
 * applies at once; a higher one (or none) only after a waiting time.
 */
export default function Limits() {
    const { t, lang } = useI18n();
    const { api } = useApp();
    const queries = useQueryClient();
    const limits = useQuery({ queryKey: ['limits'], queryFn: () => api.payment.limits() });
    const [form, setForm] = useState<Record<LimitPeriod, string>>(empty);
    const [initial, setInitial] = useState<Record<LimitPeriod, string>>(empty);
    const [saved, setSaved] = useState(false);

    // the form starts from what each limit is becoming: the pending raise
    // where there is one, else the player's own limit
    const data = limits.data;
    useEffect(() => {
        if (!data) return;
        const next = { ...empty };
        for (const l of data.limits) {
            const v = l.pending ? l.pending.own_limit : l.own_limit;
            next[l.period] = v === null ? '' : String(v);
        }
        setForm(next);
        setInitial(next);
    }, [data]);

    if (limits.isError) return <Notice kind="error">{errorText(t, limits.error)}</Notice>;
    if (!data) return <p className="muted">{t('form.busy')}</p>;

    async function save() {
        setSaved(false);
        // only the periods changed here: another period's pending raise
        // (and its time) stays as it is
        const own: OwnLimits = {};
        for (const p of periods) {
            const v = form[p].trim();
            if (v !== initial[p]) own[p] = v === '' ? null : Number(v);
        }
        if (Object.keys(own).length > 0) queries.setQueryData(['limits'], await api.payment.setLimits(own));
        setSaved(true);
    }

    const hours = Math.round(data.increase_delay / 3600);
    return (
        <>
            <h2>{t('limits.title')}</h2>
            <p className="hint">{t('limits.hint', { hours })}</p>
            <table className="table">
                <thead>
                    <tr>
                        <th>{t('limits.period')}</th>
                        <th>{t('limits.limit')}</th>
                        <th>{t('limits.used')}</th>
                        <th>{t('limits.remaining')}</th>
                    </tr>
                </thead>
                <tbody>
                    {data.limits.map((l) => (
                        <tr key={l.period} data-testid={`limit-${l.period}`}>
                            <td>{t(`limits.${l.period}` as MessageKey)}</td>
                            <td>
                                {twd(l.limit)}
                                {l.own_limit === null && <span className="muted"> ({t('limits.platform')})</span>}
                                {l.pending && (
                                    <div className="muted">
                                        {t('limits.pending', {
                                            limit: l.pending.own_limit === null ? t('limits.none') : twd(l.pending.own_limit),
                                            at: dateTime(l.pending.effective_at, lang),
                                        })}
                                    </div>
                                )}
                            </td>
                            <td>{twd(l.used)}</td>
                            <td>{twd(l.remaining)}</td>
                        </tr>
                    ))}
                </tbody>
            </table>

            <h2>{t('limits.own')}</h2>
            <AsyncForm submit={save} label={t('form.save')}>
                <p className="hint">{t('limits.ownHint')}</p>
                {data.limits.map((l) => (
                    <Field
                        key={l.period}
                        label={t('limits.ownField', { period: t(`limits.${l.period}` as MessageKey), max: twd(l.platform_limit) })}
                        value={form[l.period]}
                        onChange={(v) => setForm((f) => ({ ...f, [l.period]: v.replace(/\D/g, '') }))}
                        inputMode="numeric"
                    />
                ))}
                {saved && <Notice kind="success">{t('limits.saved')}</Notice>}
            </AsyncForm>
        </>
    );
}
