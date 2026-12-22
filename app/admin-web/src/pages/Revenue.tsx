// Revenue: platform's gaming figures by period and by game
// (docs/12-accounting.md#admin-finance-pages).
import { ReloadOutlined } from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import { Button, Card, Flex, Spin, Table, Typography } from 'antd';
import { lazy, Suspense, useState } from 'react';
import type { GameFigures, RevenuePeriod } from '../api/admin';
import { useServices } from '../context';
import { credits, errorText, signedCredits } from '../format';
import { useI18n, type MessageKey } from '../i18n';
import { count, dayRange, defaultRange, ExportButton, percent, PeriodCell, PeriodPicker, Tiles, type Period } from './reports';

const ReportChart = lazy(() => import('./ReportChart'));

const money = (c: number) => <span className="nowrap amount">{credits(c)}</span>;
const signed = (c: number) => (
    <Typography.Text type={c < 0 ? 'danger' : undefined} className="nowrap amount">
        {signedCredits(c)}
    </Typography.Text>
);
const right = 'right' as const;

/** The figures of the whole range, summed over its periods. */
export function totals(rows: RevenuePeriod[]) {
    const t = { bets: 0, wins: 0, ggr: 0, bonuses: 0, ngr: 0, players: 0 };
    for (const r of rows) {
        t.bets += r.bets;
        t.wins += r.wins;
        t.ggr += r.ggr;
        t.bonuses += r.bonuses;
        t.ngr += r.ngr;
        t.players = Math.max(t.players, r.players);
    }
    return { ...t, rtp: t.bets > 0 ? t.wins / t.bets : 0 };
}

export default function Revenue() {
    const { api } = useServices();
    const { t } = useI18n();
    const [period, setPeriod] = useState<Period>({ group: 'day', range: defaultRange('day') });
    const range = dayRange(period.group, period.range);
    const summary = useQuery({ queryKey: ['revenue', range, period.group], queryFn: () => api.revenue(range, period.group) });
    const games = useQuery({ queryKey: ['game-report', range, period.group], queryFn: () => api.gameReport(range, period.group) });
    const rows = summary.data ?? [];
    const sum = totals(rows);
    const by = t(`reports.by.${period.group}` as MessageKey);

    const columns = [
        { title: t('reports.period'), dataIndex: 'period', fixed: 'left' as const, render: (p: string, r: RevenuePeriod) => <PeriodCell period={p} closed={r.closed} /> },
        { title: t('chart.bets'), dataIndex: 'bets', align: right, render: money },
        { title: t('chart.wins'), dataIndex: 'wins', align: right, render: money },
        { title: 'GGR', dataIndex: 'ggr', align: right, render: signed },
        { title: 'RTP', dataIndex: 'rtp', align: right, render: (v: number, r: RevenuePeriod) => (r.bets > 0 ? percent(v) : '—') },
        { title: t('revenue.bonuses'), dataIndex: 'bonuses', align: right, render: money },
        { title: 'NGR', dataIndex: 'ngr', align: right, render: signed },
        { title: t('revenue.corrections'), dataIndex: 'adjustments', align: right, render: signed },
        { title: t('member.topUps'), dataIndex: 'deposits', align: right, render: money },
        { title: t('chart.rounds'), dataIndex: 'rounds', align: right, render: count },
        { title: t('revenue.players'), dataIndex: 'players', align: right, render: count },
        { title: t('revenue.newWallets'), dataIndex: 'new_wallets', align: right, render: count },
    ];
    const gameColumns = [
        { title: t('dashboard.game'), dataIndex: 'game_code' },
        { title: t('revenue.provider'), dataIndex: 'provider', render: (p: string) => p || <Typography.Text type="secondary">{t('revenue.notInCatalog')}</Typography.Text> },
        { title: t('chart.bets'), dataIndex: 'bets', align: right, render: money },
        { title: t('chart.wins'), dataIndex: 'wins', align: right, render: money },
        { title: 'GGR', dataIndex: 'ggr', align: right, render: signed },
        { title: 'RTP', dataIndex: 'rtp', align: right, render: (v: number, g: GameFigures) => (g.bets > 0 ? percent(v) : '—') },
        { title: t('chart.rounds'), dataIndex: 'rounds', align: right, render: count },
        { title: t('revenue.players'), dataIndex: 'players', align: right, render: count },
    ];

    return (
        <Flex vertical gap={16}>
            <Flex justify="space-between" align="center" wrap gap={12}>
                <Typography.Title level={3} style={{ margin: 0 }}>
                    {t('nav.revenue')}
                </Typography.Title>
                <Flex gap={8} wrap>
                    <PeriodPicker value={period} onChange={setPeriod} />
                    <Button icon={<ReloadOutlined />} aria-label={t('common.reload')} onClick={() => void Promise.all([summary.refetch(), games.refetch()])} />
                </Flex>
            </Flex>
            {summary.error && <Typography.Text type="danger">{errorText(t, summary.error)}</Typography.Text>}
            <Tiles
                loading={summary.isLoading}
                tiles={[
                    { title: t('chart.bets'), value: credits(sum.bets), hint: t('revenue.betsHint') },
                    { title: t('chart.wins'), value: credits(sum.wins) },
                    { title: 'GGR', value: signedCredits(sum.ggr), hint: t('revenue.ggrHint'), tone: sum.ggr < 0 ? 'down' : undefined },
                    { title: 'RTP', value: sum.bets > 0 ? percent(sum.rtp) : '—', hint: t('revenue.rtpHint') },
                    { title: t('revenue.bonuses'), value: credits(sum.bonuses), hint: t('revenue.bonusesHint') },
                    { title: 'NGR', value: signedCredits(sum.ngr), hint: t('revenue.ngrHint'), tone: sum.ngr < 0 ? 'down' : undefined },
                    {
                        title: t('dashboard.activePlayers'),
                        value: count(sum.players),
                        hint: rows.length > 1 ? t(`revenue.playersHint.${period.group}` as MessageKey) : t('revenue.playersHint'),
                    },
                ]}
            />
            <Card title={t('revenue.trend')} size="small">
                <Suspense fallback={<Spin />}>
                    <ReportChart
                        unit={t('common.credits')}
                        periods={rows.map((r) => r.period)}
                        series={[
                            { name: 'GGR', type: 'bar', data: rows.map((r) => r.ggr / 100) },
                            { name: 'NGR', type: 'bar', data: rows.map((r) => r.ngr / 100) },
                            { name: t('chart.bets'), type: 'line', data: rows.map((r) => r.bets / 100) },
                        ]}
                    />
                </Suspense>
            </Card>
            <Card title={by} size="small" extra={<ExportButton report="revenue" query={{ ...range, group: period.group }} disabled={!rows.length} />}>
                <Table<RevenuePeriod>
                    rowKey="period"
                    size="small"
                    columns={columns}
                    dataSource={[...rows].reverse()}
                    loading={summary.isLoading}
                    scroll={{ x: 1300 }}
                    pagination={{ pageSize: 31, hideOnSinglePage: true }}
                    data-testid="revenue-table"
                />
            </Card>
            <Card title={t('revenue.byGame')} size="small" extra={<ExportButton report="games" query={{ ...range, group: period.group }} disabled={!games.data?.length} />}>
                {games.error && <Typography.Text type="danger">{errorText(t, games.error)}</Typography.Text>}
                <Table<GameFigures>
                    rowKey="game_code"
                    size="small"
                    columns={gameColumns}
                    dataSource={games.data}
                    loading={games.isLoading}
                    scroll={{ x: 900 }}
                    pagination={false}
                    data-testid="games-table"
                />
            </Card>
            <Typography.Text type="secondary">
                {t('revenue.note', { from: range.from, to: range.to })}
            </Typography.Text>
        </Flex>
    );
}
