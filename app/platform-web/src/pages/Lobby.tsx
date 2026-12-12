import { useQuery } from '@tanstack/react-query';
import { useState } from 'react';
import { Notice } from '../components';
import { useApp } from '../context';
import { errorText, useI18n } from '../i18n';

/**
 * Games and announcements from platform's catalog. Play asks platform for the
 * game's launch URL, which carries a one-time token, and opens it in a new tab
 * (an iframe on this page from phase 4.6.3). The balance is fetched again when
 * the player comes back to this tab.
 */
export default function Lobby() {
    const { t, lang } = useI18n();
    const { api } = useApp();
    const lobby = useQuery({ queryKey: ['lobby'], queryFn: () => api.platform.lobby() });
    const [launching, setLaunching] = useState('');
    const [launchError, setLaunchError] = useState<unknown>(null);

    async function play(code: string) {
        // open the tab in the click itself, or a popup blocker stops it
        const tab = window.open('about:blank', '_blank');
        if (tab) tab.opener = null; // the game page cannot reach back into this one
        setLaunching(code);
        setLaunchError(null);
        try {
            const { url } = await api.platform.launch(code, lang);
            if (tab) tab.location.href = url;
            else window.location.href = url; // popups blocked: play in this tab
        } catch (err) {
            tab?.close();
            setLaunchError(err);
        } finally {
            setLaunching('');
        }
    }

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
                {launchError !== null && <Notice kind="error">{errorText(t, launchError)}</Notice>}
                {games.length === 0 && <p className="muted">{t('lobby.empty')}</p>}
                <ul className="games">
                    {games.map((g) => (
                        <li key={g.code} className="game">
                            <strong>{g.name}</strong>
                            {g.status === 'active' ? (
                                <button type="button" disabled={launching !== ''} onClick={() => void play(g.code)}>
                                    {launching === g.code ? t('form.busy') : t('lobby.play')}
                                </button>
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
