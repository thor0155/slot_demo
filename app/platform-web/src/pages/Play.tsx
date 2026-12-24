import { useQueryClient } from '@tanstack/react-query';
import { useCallback, useEffect, useRef, useState } from 'react';
import { ArrowLeftOutlined } from '@ant-design/icons';
import { Button, Flex, Skeleton, Tag, Typography } from 'antd';
import { Link, useNavigate, useParams } from 'react-router';
import { Notice } from '../components';
import { useApp } from '../context';
import { errorText, useI18n } from '../i18n';
import { useGames } from './Lobby';

/** What the game posts when the player leaves it (docs/11-platform-web.md). */
export function isCloseMessage(data: unknown): boolean {
    return typeof data === 'object' && data !== null && (data as { type?: unknown }).type === 'close';
}

/**
 * Plays a game in an iframe under the site's header. Platform gives a launch
 * URL with a one-time token; the game trades it for its own session and talks
 * to game alone. When the game posts {type: "close"}, or the player presses back,
 * the page returns to the lobby. However the player leaves (also the browser's
 * back or the header's links), the balance is fetched again: the game moved it.
 *
 * demo: demo play (docs/11-platform-web.md#demo-play), signed in or not: a
 * demo launch, and the game plays with virtual credits, never the wallet.
 */
export default function Play({ demo = false }: { demo?: boolean }) {
    const { code = '' } = useParams();
    const { t, lang } = useI18n();
    const { api } = useApp();
    const navigate = useNavigate();
    const queries = useQueryClient();
    const frame = useRef<HTMLIFrameElement>(null);
    const [url, setUrl] = useState('');
    const [error, setError] = useState<unknown>(null);
    const games = useGames();
    const name = games.data?.games.find((g) => g.code === code)?.name ?? code;

    // One launch per visit: the token works once, and the language is the one
    // the player had when pressing Play (switching it does not relaunch).
    const started = useRef(false);
    useEffect(() => {
        if (started.current) return;
        started.current = true;
        (demo ? api.platform.demo(code, lang) : api.platform.launch(code, lang)).then((r) => setUrl(r.url), setError);
    }, [api, code, lang, demo]);

    // on leaving, by any route: the header stays mounted, and no window focus
    // comes to refetch the wallet as it did when games opened in another tab
    useEffect(
        () => () => {
            for (const key of ['wallet', 'lobby', 'ledger', 'rounds']) void queries.invalidateQueries({ queryKey: [key] });
        },
        [queries],
    );

    const close = useCallback(() => navigate('/', { replace: true }), [navigate]);

    useEffect(() => {
        if (!url) return;
        const origin = new URL(url).origin;
        function onMessage(e: MessageEvent) {
            // only our game frame may close it
            if (e.source !== frame.current?.contentWindow || e.origin !== origin || !isCloseMessage(e.data)) return;
            close();
        }
        window.addEventListener('message', onMessage);
        return () => window.removeEventListener('message', onMessage);
    }, [url, close]);

    return (
        <Flex vertical gap={16} className="play">
            <Flex justify="space-between" align="center" gap={12}>
                <Flex align="center" gap={8}>
                    <Typography.Title level={3} style={{ margin: 0 }}>
                        {name}
                    </Typography.Title>
                    {demo && <Tag color="purple">{t('play.demo')}</Tag>}
                </Flex>
                <Button icon={<ArrowLeftOutlined aria-hidden />} onClick={close}>
                    {t('play.back')}
                </Button>
            </Flex>
            {error !== null && (
                <>
                    <Notice kind="error">{errorText(t, error)}</Notice>
                    <Link to="/">{t('play.back')}</Link>
                </>
            )}
            {error === null && !url && <Skeleton.Node active className="game-frame" style={{ width: '100%', height: 'auto' }} />}
            {url && (
                <iframe
                    ref={frame}
                    className="game-frame"
                    src={url}
                    title={name}
                    // scripts and its own origin (storage, CORS to game); no popups,
                    // no navigating this page
                    sandbox="allow-scripts allow-same-origin"
                    allow="fullscreen; autoplay"
                />
            )}
        </Flex>
    );
}
