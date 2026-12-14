import { NotificationOutlined, PlayCircleFilled, ToolOutlined } from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import { Card, Empty, Flex, Skeleton, Tag, Typography } from 'antd';
import { useState } from 'react';
import { Link } from 'react-router';
import type { LobbyGame } from '../api/platform';
import { Notice } from '../components';
import { platformAsset } from '../config';
import { useApp, useUser } from '../context';
import { errorText, useI18n } from '../i18n';

/**
 * Games and announcements from platform's catalog. Each game shows the icon
 * its provider uploaded. Play opens the game on this site, in an iframe
 * (Play.tsx).
 */
export default function Lobby() {
    const { t } = useI18n();
    const { api } = useApp();
    const user = useUser();
    const lobby = useQuery({ queryKey: ['lobby'], queryFn: () => api.platform.lobby() });

    const hero = (
        <div className="hero">
            <Typography.Title level={2} style={{ margin: 0 }}>
                {t('lobby.welcome', { name: user?.nickname || user?.email || '' })}
            </Typography.Title>
            <Typography.Text type="secondary">{t('lobby.subtitle')}</Typography.Text>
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
    const { games, announcements } = lobby.data;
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
                                <span className="game-name">{g.name}</span>
                                {g.status === 'active' ? (
                                    <Link className="play-button" to={`/play/${encodeURIComponent(g.code)}`}>
                                        <PlayCircleFilled aria-hidden />
                                        {t('lobby.play')}
                                    </Link>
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
        </Flex>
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
