import { useQuery } from '@tanstack/react-query';
import { useState } from 'react';
import { Link } from 'react-router';
import type { LobbyGame } from '../api/platform';
import { Notice } from '../components';
import { platformAsset } from '../config';
import { useApp } from '../context';
import { errorText, useI18n } from '../i18n';

/**
 * Games and announcements from platform's catalog. Each game shows the icon
 * its provider uploaded. Play opens the game on this site, in an iframe
 * (Play.tsx).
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
                            <GameIcon game={g} />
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

/**
 * The game's icon, or its initial when it has none or the image fails. The
 * failure is the URL's: a new icon (a new icon_url) is tried again.
 */
export function GameIcon({ game }: { game: LobbyGame }) {
    const { config } = useApp();
    const [failedUrl, setFailedUrl] = useState<string | null>(null);
    if (!game.icon_url || failedUrl === game.icon_url) {
        return (
            <span className="game-icon placeholder" aria-hidden="true">
                {game.name.charAt(0)}
            </span>
        );
    }
    return (
        <img
            className="game-icon"
            src={platformAsset(config, game.icon_url)}
            alt=""
            loading="lazy"
            onError={() => setFailedUrl(game.icon_url ?? null)}
        />
    );
}
