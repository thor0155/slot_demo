import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { useState } from 'react';
import { ledgerTypes, type LedgerType } from '../../api/platform';
import { Notice, Pager } from '../../components';
import { useApp } from '../../context';
import { credits, dateTime, signedCredits } from '../../format';
import { errorText, useI18n } from '../../i18n';

const size = 10;

export default function WalletHistory() {
    const { t, lang } = useI18n();
    const { api } = useApp();
    const [page, setPage] = useState(1);
    const [type, setType] = useState<LedgerType | ''>('');
    const list = useQuery({
        queryKey: ['ledger', page, type],
        queryFn: () => api.platform.ledger({ page, size, type: type || undefined }),
        placeholderData: keepPreviousData,
    });

    return (
        <>
            <label className="field inline">
                <span>{t('table.type')}</span>
                <select value={type} onChange={(e) => (setType(e.target.value as LedgerType | ''), setPage(1))}>
                    <option value="">{t('table.allTypes')}</option>
                    {ledgerTypes.map((x) => (
                        <option key={x} value={x}>
                            {t(`ledger.type.${x}`)}
                        </option>
                    ))}
                </select>
            </label>
            {list.isError && <Notice kind="error">{errorText(t, list.error)}</Notice>}
            <table>
                <thead>
                    <tr>
                        <th>{t('table.time')}</th>
                        <th>{t('table.type')}</th>
                        <th className="num">{t('table.amount')}</th>
                        <th className="num">{t('table.balance')}</th>
                    </tr>
                </thead>
                <tbody>
                    {list.data?.items.map((e) => (
                        <tr key={e.id}>
                            <td>{dateTime(e.created_at, lang)}</td>
                            <td>{t(`ledger.type.${e.type}`)}</td>
                            <td className={`num ${e.amount < 0 ? 'neg' : 'pos'}`}>{signedCredits(e.amount)}</td>
                            <td className="num">{credits(e.balance_after)}</td>
                        </tr>
                    ))}
                </tbody>
            </table>
            {list.data?.items.length === 0 && <p className="muted">{t('table.empty')}</p>}
            {list.data && <Pager page={page} size={size} total={list.data.page.total} onPage={setPage} />}
        </>
    );
}
