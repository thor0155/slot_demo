// Revenue: platform's gaming figures by period and by game
// (docs/12-accounting.md#admin-finance-pages).
import { ReloadOutlined } from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import { Button, Card, Flex, Spin, Table, Typography } from 'antd';
import { lazy, Suspense, useState } from 'react';
import type { GameFigures, RevenuePeriod } from '../api/admin';
import { useServices } from '../context';
import { credits, errorText, signedCredits } from '../format';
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
    const [period, setPeriod] = useState<Period>({ group: 'day', range: defaultRange('day') });
    const range = dayRange(period.group, period.range);
    const summary = useQuery({ queryKey: ['revenue', range, period.group], queryFn: () => api.revenue(range, period.group) });
    const games = useQuery({ queryKey: ['game-report', range, period.group], queryFn: () => api.gameReport(range, period.group) });
    const rows = summary.data ?? [];
    const t = totals(rows);
    const unit = { day: 'day', month: 'month', year: 'year' }[period.group];

    const columns = [
        { title: 'Period', dataIndex: 'period', fixed: 'left' as const, render: (p: string, r: RevenuePeriod) => <PeriodCell period={p} closed={r.closed} /> },
        { title: 'Bets', dataIndex: 'bets', align: right, render: money },
        { title: 'Wins', dataIndex: 'wins', align: right, render: money },
        { title: 'GGR', dataIndex: 'ggr', align: right, render: signed },
        { title: 'RTP', dataIndex: 'rtp', align: right, render: (v: number, r: RevenuePeriod) => (r.bets > 0 ? percent(v) : '—') },
        { title: 'Bonuses', dataIndex: 'bonuses', align: right, render: money },
        { title: 'NGR', dataIndex: 'ngr', align: right, render: signed },
        { title: 'Corrections', dataIndex: 'adjustments', align: right, render: signed },
        { title: 'Top-ups', dataIndex: 'deposits', align: right, render: money },
        { title: 'Rounds', dataIndex: 'rounds', align: right, render: count },
        { title: 'Players', dataIndex: 'players', align: right, render: count },
        { title: 'New wallets', dataIndex: 'new_wallets', align: right, render: count },
    ];
    const gameColumns = [
        { title: 'Game', dataIndex: 'game_code' },
        { title: 'Provider', dataIndex: 'provider', render: (p: string) => p || <Typography.Text type="secondary">not in the catalog</Typography.Text> },
        { title: 'Bets', dataIndex: 'bets', align: right, render: money },
        { title: 'Wins', dataIndex: 'wins', align: right, render: money },
        { title: 'GGR', dataIndex: 'ggr', align: right, render: signed },
        { title: 'RTP', dataIndex: 'rtp', align: right, render: (v: number, g: GameFigures) => (g.bets > 0 ? percent(v) : '—') },
        { title: 'Rounds', dataIndex: 'rounds', align: right, render: count },
        { title: 'Players', dataIndex: 'players', align: right, render: count },
    ];

    return (
        <Flex vertical gap={16}>
            <Flex justify="space-between" align="center" wrap gap={12}>
                <Typography.Title level={3} style={{ margin: 0 }}>
                    Revenue
                </Typography.Title>
                <Flex gap={8} wrap>
                    <PeriodPicker value={period} onChange={setPeriod} />
                    <Button icon={<ReloadOutlined />} aria-label="Reload" onClick={() => void Promise.all([summary.refetch(), games.refetch()])} />
                </Flex>
            </Flex>
            {summary.error && <Typography.Text type="danger">{errorText(summary.error)}</Typography.Text>}
            <Tiles
                loading={summary.isLoading}
                tiles={[
                    { title: 'Bets', value: credits(t.bets), hint: 'Stakes that stood: bets less refunded bets' },
                    { title: 'Wins', value: credits(t.wins) },
                    { title: 'GGR', value: signedCredits(t.ggr), hint: 'Bets − wins', tone: t.ggr < 0 ? 'down' : undefined },
                    { title: 'RTP', value: t.bets > 0 ? percent(t.rtp) : '—', hint: 'Wins ÷ bets' },
                    { title: 'Bonuses', value: credits(t.bonuses), hint: 'Signup bonuses and the bonuses admins gave' },
                    { title: 'NGR', value: signedCredits(t.ngr), hint: 'GGR − bonuses', tone: t.ngr < 0 ? 'down' : undefined },
                    {
                        title: 'Active players',
                        value: count(t.players),
                        hint: rows.length > 1 ? `The most in one ${unit}: a player of several ${unit}s counts in each` : 'Players with a round in the period',
                    },
                ]}
            />
            <Card title="Trend (credits)" size="small">
                <Suspense fallback={<Spin />}>
                    <ReportChart
                        unit="Credits"
                        periods={rows.map((r) => r.period)}
                        series={[
                            { name: 'GGR', type: 'bar', data: rows.map((r) => r.ggr / 100) },
                            { name: 'NGR', type: 'bar', data: rows.map((r) => r.ngr / 100) },
                            { name: 'Bets', type: 'line', data: rows.map((r) => r.bets / 100) },
                        ]}
                    />
                </Suspense>
            </Card>
            <Card title={`By ${unit}`} size="small" extra={<ExportButton report="revenue" query={{ ...range, group: period.group }} disabled={!rows.length} />}>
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
            <Card title="By game" size="small" extra={<ExportButton report="games" query={{ ...range, group: period.group }} disabled={!games.data?.length} />}>
                {games.error && <Typography.Text type="danger">{errorText(games.error)}</Typography.Text>}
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
                Credits, by the day each ledger entry was written ({range.from} to {range.to}). A period still changing has a day not closed yet. Corrections are not in NGR.
            </Typography.Text>
        </Flex>
    );
}
