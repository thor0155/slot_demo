import { TrophyOutlined } from '@ant-design/icons';
import { Card, Col, Flex, Row, Statistic, Table, Tag, Typography } from 'antd';
import { lazy, Suspense, useEffect, useState } from 'react';
import { Link } from 'react-router';
import { useServices } from '../context';
import { credits, errorText } from '../format';
import { locale, useI18n, type MessageKey, type Translate } from '../i18n';
import { LiveClient, liveURL, type LiveStatus } from '../live/client';
import type { Dashboard as Figures, Round } from '../live/protocol';

const TrendChart = lazy(() => import('./TrendChart'));

/** How many rounds each feed shows, as the server keeps them. */
const FEED_SIZE = 50;
const BIG_WINS_SIZE = 20;

/** Merges rounds into a feed: newest first, each round once, at most max. */
export function addRounds(list: Round[], add: Round[], max: number): Round[] {
    const seen = new Set<string>();
    const out: Round[] = [];
    for (const r of [...add, ...list].sort((a, b) => b.closed_at - a.closed_at)) {
        const key = `${r.game_code}:${r.round_id}`;
        if (seen.has(key)) continue;
        seen.add(key);
        out.push(r);
        if (out.length === max) break;
    }
    return out;
}

const statusTag: Record<LiveStatus, { color: string; text: MessageKey }> = {
    connecting: { color: 'processing', text: 'dashboard.connecting' },
    live: { color: 'success', text: 'dashboard.live' },
    reconnecting: { color: 'warning', text: 'dashboard.reconnecting' },
    ended: { color: 'error', text: 'dashboard.ended' },
};

// 24-hour clock in both languages
const time = (ms: number) => new Date(ms).toLocaleTimeString(locale(), { hour12: false });
const percent = (v: number) => `${(v * 100).toFixed(2)}%`;

/** The feed's columns; compact puts the game under the member, for the narrow big wins card. */
function roundColumns(t: Translate, compact = false) {
    const member = {
        title: t('common.member'),
        key: 'member',
        ellipsis: true,
        render: (_: unknown, r: Round) => {
            const link = <Link to={`/members/${r.user_id}`}>{r.nickname || `#${r.user_id}`}</Link>;
            return compact ? (
                <Flex vertical>
                    {link}
                    <Typography.Text type="secondary" ellipsis>
                        {r.game_code}
                    </Typography.Text>
                </Flex>
            ) : (
                link
            );
        },
    };
    return [
        { title: t('common.time'), dataIndex: 'closed_at', width: compact ? 84 : 92, render: (v: number) => <span className="nowrap">{time(v)}</span> },
        member,
        ...(compact ? [] : [{ title: t('dashboard.game'), dataIndex: 'game_code', ellipsis: true }]),
        { title: t('dashboard.bet'), dataIndex: 'bet', width: compact ? 76 : 96, align: 'right' as const, render: (v: number) => credits(v) },
        {
            title: t('dashboard.win'),
            dataIndex: 'win',
            width: compact ? 92 : 104,
            align: 'right' as const,
            render: (v: number, r: Round) => <Typography.Text type={r.big ? 'warning' : undefined} strong={r.big}>{credits(v)}</Typography.Text>,
        },
        {
            title: '×',
            dataIndex: 'multiple',
            width: compact ? 68 : 76,
            align: 'right' as const,
            render: (v: number, r: Round) => (r.bet > 0 ? (r.big ? <Tag color="gold">{v}×</Tag> : `${v}×`) : <Typography.Text type="secondary">{t('dashboard.free')}</Typography.Text>),
        },
    ];
}

/**
 * The live dashboard: today's figures and the trend, pushed every second,
 * and the rounds as they close. It reads the figures and feeds once on
 * opening; the WebSocket keeps them current.
 */
export default function Dashboard() {
    const { api, session, socket } = useServices();
    const { t } = useI18n();
    const [figures, setFigures] = useState<Figures | null>(null);
    const [rounds, setRounds] = useState<Round[]>([]);
    const [bigWins, setBigWins] = useState<Round[]>([]);
    const [status, setStatus] = useState<LiveStatus>('connecting');
    const [error, setError] = useState<unknown>(null);

    useEffect(() => {
        const newer = (d: Figures) => setFigures((cur) => (cur && cur.at > d.at ? cur : d));
        const live = new LiveClient(liveURL(), socket, session, {
            tick: newer,
            round: (r) => setRounds((l) => addRounds(l, [r], FEED_SIZE)),
            bigWin: (r) => setBigWins((l) => addRounds(l, [r], BIG_WINS_SIZE)),
            status: setStatus,
        });
        live.start();
        let gone = false;
        Promise.all([api.dashboard(), api.dashboardFeed()])
            .then(([d, f]) => {
                if (gone) return;
                if (d?.today) newer(d);
                setRounds((l) => addRounds(l, f?.rounds ?? [], FEED_SIZE));
                setBigWins((l) => addRounds(l, f?.big_wins ?? [], BIG_WINS_SIZE));
            })
            .catch((err) => !gone && setError(err));
        return () => {
            gone = true;
            live.stop();
        };
    }, [api, session, socket]);

    const today = figures?.today;
    const stats = [
        { key: 'online', title: t('nav.online'), value: figures ? (figures.online < 0 ? '—' : figures.online) : '—' },
        { key: 'bet', title: t('dashboard.betsToday'), value: today ? credits(today.bet) : '—' },
        { key: 'win', title: t('dashboard.winsToday'), value: today ? credits(today.win) : '—' },
        { key: 'ggr', title: t('dashboard.ggrToday'), value: today ? credits(today.ggr) : '—' },
        { key: 'rtp', title: t('dashboard.rtpToday'), value: today ? percent(today.rtp) : '—' },
        { key: 'rounds', title: t('dashboard.roundsToday'), value: today ? today.rounds.toLocaleString(locale()) : '—' },
        { key: 'players', title: t('dashboard.activePlayers'), value: today ? today.players.toLocaleString(locale()) : '—' },
    ];
    const tag = statusTag[status];

    return (
        <Flex vertical gap={16}>
            <Flex align="center" justify="space-between" wrap gap={8}>
                <Typography.Title level={3} style={{ margin: 0 }}>
                    {t('nav.dashboard')}
                </Typography.Title>
                <Flex align="center" gap={8}>
                    {today && <Typography.Text type="secondary">{t('dashboard.today', { date: today.date })}</Typography.Text>}
                    <Tag color={tag.color} data-testid="dashboard-status">
                        {t(tag.text)}
                    </Tag>
                </Flex>
            </Flex>
            {error != null && <Typography.Text type="danger">{errorText(t, error)}</Typography.Text>}
            <Row gutter={[16, 16]}>
                {stats.map((s) => (
                    <Col key={s.key} flex="1 1 160px">
                        <Card size="small">
                            <Statistic title={s.title} value={s.value} data-testid={`stat-${s.key}`} />
                        </Card>
                    </Col>
                ))}
            </Row>
            <Card title={t('dashboard.last60')} size="small">
                <Suspense fallback={<div style={{ height: 300 }} />}>{figures && <TrendChart minutes={figures.minutes} />}</Suspense>
            </Card>
            <Row gutter={[16, 16]}>
                <Col xs={24} xl={14}>
                    <Card title={t('dashboard.latest')} size="small">
                        <Table<Round>
                            rowKey={(r) => `${r.game_code}:${r.round_id}`}
                            columns={roundColumns(t)}
                            dataSource={rounds}
                            size="small"
                            pagination={false}
                            scroll={{ x: 620, y: 420 }}
                            data-testid="feed-table"
                        />
                    </Card>
                </Col>
                <Col xs={24} xl={10}>
                    <Card
                        title={
                            <span>
                                <TrophyOutlined style={{ color: '#faad14' }} /> {t('dashboard.bigWins')}
                            </span>
                        }
                        size="small"
                    >
                        <Table<Round>
                            rowKey={(r) => `${r.game_code}:${r.round_id}`}
                            columns={roundColumns(t, true)}
                            dataSource={bigWins}
                            size="small"
                            pagination={false}
                            scroll={{ x: 420, y: 420 }}
                            data-testid="bigwins-table"
                        />
                    </Card>
                </Col>
            </Row>
        </Flex>
    );
}
