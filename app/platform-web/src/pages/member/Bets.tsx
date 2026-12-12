import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { useState } from 'react';
import { Notice, Pager } from '../../components';
import { useApp } from '../../context';
import { credits, dateTime } from '../../format';
import { errorText, useI18n } from '../../i18n';

const size = 10;

/**
 * Rounds as platform records them: bet, win and time. The grid of a round
 * stays with the game (docs/11-platform-web.md).
 */
export default function Bets() {
    const { t, lang } = useI18n();
    const { api } = useApp();
    const [page, setPage] = useState(1);
    const list = useQuery({
        queryKey: ['rounds', page],
        queryFn: () => api.platform.rounds({ page, size }),
        placeholderData: keepPreviousData,
    });
    const lobby = useQuery({ queryKey: ['lobby'], queryFn: () => api.platform.lobby() });
    const name = (code: string) => lobby.data?.games.find((g) => g.code === code)?.name ?? code;

    return (
        <>
            {list.isError && <Notice kind="error">{errorText(t, list.error)}</Notice>}
            <table>
                <thead>
                    <tr>
                        <th>{t('table.time')}</th>
                        <th>{t('table.game')}</th>
                        <th>{t('table.round')}</th>
                        <th className="num">{t('table.bet')}</th>
                        <th className="num">{t('table.win')}</th>
                        <th>{t('table.status')}</th>
                    </tr>
                </thead>
                <tbody>
                    {list.data?.items.map((r) => (
                        <tr key={r.id}>
                            <td>{dateTime(r.created_at, lang)}</td>
                            <td>{name(r.game_code)}</td>
                            <td className="mono">{r.round_id}</td>
                            <td className="num">{credits(r.bet)}</td>
                            <td className="num">{credits(r.win)}</td>
                            <td>{t(r.status === 'open' ? 'round.open' : 'round.closed')}</td>
                        </tr>
                    ))}
                </tbody>
            </table>
            {list.data?.items.length === 0 && <p className="muted">{t('table.empty')}</p>}
            {list.data && <Pager page={page} size={size} total={list.data.page.total} onPage={setPage} />}
        </>
    );
}
