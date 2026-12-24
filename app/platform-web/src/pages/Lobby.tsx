import { ExperimentOutlined, InfoCircleOutlined, NotificationOutlined, PlayCircleFilled, ToolOutlined } from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import { Button, Card, Descriptions, Empty, Flex, Modal, Skeleton, Tag, Typography } from 'antd';
import { useState } from 'react';
import { Link } from 'react-router';
import type { LobbyGame, Showcase } from '../api/platform';
import { Notice } from '../components';
import { platformAsset } from '../config';
import { useApp, useUser } from '../context';
import { errorText, useI18n } from '../i18n';

/**
 * The games and announcements of platform's catalog: a player's lobby, or,
 * signed out, the showcase anyone sees. The games' cards and their info
 * dialogs work alike in both.
 */
export function useGames() {
    const { api } = useApp();
    const user = useUser();
    const lobby = useQuery({ queryKey: ['lobby'], queryFn: () => api.platform.lobby(), enabled: !!user });
    const showcase = useQuery({ queryKey: ['showcase'], queryFn: () => api.platform.showcase(), enabled: !user });
    return user ? lobby : showcase;
}

/**
 * Games and announcements from platform's catalog. Each game shows the icon
 * its provider uploaded, and an info button when its provider gave its info
 * (RTP, volatility, maximum win, a description). Play opens the game on this
 * site, in an iframe (Play.tsx); Demo opens it with virtual credits, signed
 * in or not. Signed out, Play leads to signing in.
 */
export default function Lobby() {
    const { t } = useI18n();
    const user = useUser();
    const lobby = useGames();
    const [info, setInfo] = useState<LobbyGame | null>(null);

    const hero = (
        <div className="hero">
            <Typography.Title level={2} style={{ margin: 0 }}>
                {user ? t('lobby.welcome', { name: user.nickname || user.email || '' }) : t('lobby.visitor')}
            </Typography.Title>
            <Typography.Text type="secondary">{user ? t('lobby.subtitle') : t('lobby.visitorSubtitle')}</Typography.Text>
        </div>
    );
    if (lobby.isError) return <Notice kind="error">{errorText(t, lobby.error)}</Notice>;
    if (!lobby.data) {
        return (
            <Flex vertical gap={24}>
                {hero}
                <Skeleton active />
            </Flex>
        );
    }
    const { games, announcements }: Showcase = lobby.data;
    return (
        <Flex vertical gap={24}>
            {hero}
            {announcements.length > 0 && (
                <Card size="small" title={<Flex gap={8}><NotificationOutlined aria-hidden />{t('lobby.announcements')}</Flex>}>
                    <ul className="announcements" style={{ margin: 0, paddingLeft: 20 }}>
                        {announcements.map((a) => (
                            <li key={a.id}>{a.text}</li>
                        ))}
                    </ul>
                </Card>
            )}
            <section>
                <Typography.Title level={4}>{t('lobby.games')}</Typography.Title>
                {games.length === 0 && <Empty description={t('lobby.empty')} />}
                <ul className="games">
                    {games.map((g) => (
                        <li key={g.code}>
                            <Card className="game" cover={<GameIcon game={g} />}>
                                <Flex align="center" justify="space-between" gap={8}>
                                    <span className="game-name">{g.name}</span>
                                    {g.info && (
                                        <Button type="text" size="small" icon={<InfoCircleOutlined />}
                                            aria-label={t('lobby.info', { name: g.name })} onClick={() => setInfo(g)} />
                                    )}
                                </Flex>
                                {g.status === 'active' ? (
                                    <PlayActions game={g} />
                                ) : (
                                    <Tag icon={<ToolOutlined aria-hidden />} color="warning" style={{ alignSelf: 'flex-start' }}>
                                        {t('lobby.maintenance')}
                                    </Tag>
                                )}
                            </Card>
                        </li>
                    ))}
                </ul>
            </section>
            {info && <GameInfoDialog game={info} onClose={() => setInfo(null)} />}
        </Flex>
    );
}

/**
 * Play and Demo. Signed out, Play goes to signing in, which then opens the
 * game (Login's next); Demo needs no sign-in.
 */
function PlayActions({ game }: { game: LobbyGame }) {
    const { t } = useI18n();
    const user = useUser();
    const code = encodeURIComponent(game.code);
    return (
        <div className="play-actions">
            <Link className="play-button" to={user ? `/play/${code}` : '/login'} state={user ? undefined : { next: `/play/${code}` }}>
                <PlayCircleFilled aria-hidden />
                {t('lobby.play')}
            </Link>
            <Link className="play-button demo" to={`/demo/${code}`} aria-label={t('lobby.demoOf', { name: game.name })}>
                <ExperimentOutlined aria-hidden />
                {t('lobby.demo')}
            </Link>
        </div>
    );
}

/** "96.00%" for 9600 basis points. */
export const rtpText = (bp: number) => `${(bp / 100).toFixed(2)}%`;

/**
 * A game's info, as its provider gave it: the description in the language
 * shown (English when there is none in it), RTP, volatility and maximum win.
 */
export function GameInfoDialog({ game, onClose }: { game: LobbyGame; onClose: () => void }) {
    const { t, lang } = useI18n();
    const info = game.info!;
    return (
        <Modal open title={game.name} onCancel={onClose} width={480}
            footer={game.status === 'active' ? <PlayActions game={game} /> : null}>
            <Flex vertical gap={16}>
                <Typography.Paragraph style={{ margin: 0 }}>{info.description[lang] ?? info.description.en}</Typography.Paragraph>
                <Descriptions column={1} size="small" bordered items={[
                    { key: 'rtp', label: t('lobby.info.rtp'), children: rtpText(info.rtp_bp) },
                    { key: 'vol', label: t('lobby.info.volatility'), children: t(`lobby.volatility.${info.volatility}`) },
                    { key: 'max', label: t('lobby.info.maxWin'), children: t('lobby.info.maxWinX', { x: info.max_win_x.toLocaleString('en-US') }) },
                ]} />
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>{t('lobby.info.note')}</Typography.Text>
            </Flex>
        </Modal>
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
