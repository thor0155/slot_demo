import { useQuery } from '@tanstack/react-query';
import { Notice } from '../components';
import { useApp } from '../context';
import { errorText, useI18n } from '../i18n';

/**
 * Games and announcements from platform's catalog. Until the launch flow of
 * phase 4.6.2, Play opens the Cocos client, which has its own sign-in.
 */
export default function Lobby() {
    const { t } = useI18n();
    const { api, config } = useApp();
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
                                <a className="button" href={config.gameClientUrl} target="_blank" rel="noopener">
                                    {t('lobby.play')}
                                </a>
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
