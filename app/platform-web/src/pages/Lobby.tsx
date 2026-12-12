import { useQuery } from '@tanstack/react-query';
import { Link } from 'react-router';
import { Notice } from '../components';
import { useApp } from '../context';
import { errorText, useI18n } from '../i18n';

/**
 * Games and announcements from platform's catalog. Play opens the game on
 * this site, in an iframe (Play.tsx).
 */
export default function Lobby() {
    const { t } = useI18n();
    const { api } = useApp();
    const lobby = useQuery({ queryKey: ['lobby'], queryFn: () => api.platform.lobby() });

    if (lobby.isError) return <Notice kind="error">{errorText(t, lobby.error)}</Notice>;
    if (!lobby.data) return <p className="muted">{t('form.busy')}</p>;
    const { games, announcements } = lobby.data;
    return (
        <>
            {announcements.length > 0 && (
                <section className="card">
                    <h2>{t('lobby.announcements')}</h2>
                    <ul className="announcements">
                        {announcements.map((a) => (
                            <li key={a.id}>{a.text}</li>
                        ))}
                    </ul>
                </section>
            )}
            <section className="card">
                <h2>{t('lobby.games')}</h2>
                {games.length === 0 && <p className="muted">{t('lobby.empty')}</p>}
                <ul className="games">
                    {games.map((g) => (
                        <li key={g.code} className="game">
                            <strong>{g.name}</strong>
                            {g.status === 'active' ? (
                                <Link className="button" to={`/play/${encodeURIComponent(g.code)}`}>
                                    {t('lobby.play')}
                                </Link>
                            ) : (
                                <span className="tag">{t('lobby.maintenance')}</span>
                            )}
                        </li>
                    ))}
                </ul>
            </section>
        </>
    );
}
