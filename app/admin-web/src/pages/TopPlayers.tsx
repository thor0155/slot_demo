// Top players: platform's ranking of a range by GGR, bets or wins.
import { ReloadOutlined } from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import { Button, Card, Flex, Segmented, Select, Table, Typography } from 'antd';
import { useState } from 'react';
import { Link } from 'react-router';
import type { PlayerSort, TopPlayer } from '../api/admin';
import { useServices } from '../context';
import { credits, errorText, signedCredits } from '../format';
import { count, dayRange, defaultRange, ExportButton, PeriodPicker, type Period } from './reports';

const right = 'right' as const;
const money = (c: number) => <span className="nowrap amount">{credits(c)}</span>;

const sorts = [
    { value: 'ggr', label: 'GGR' },
    { value: 'bets', label: 'Bets' },
    { value: 'wins', label: 'Wins' },
];

export default function TopPlayers() {
    const { api } = useServices();
    const [period, setPeriod] = useState<Period>({ group: 'day', range: defaultRange('day') });
    const [sort, setSort] = useState<PlayerSort>('ggr');
    const [limit, setLimit] = useState(20);
    const range = dayRange('day', period.range);
    const players = useQuery({ queryKey: ['top-players', range, sort, limit], queryFn: () => api.topPlayers(range, sort, limit) });

    const columns = [
        { title: '#', dataIndex: 'rank', width: 56 },
        {
            title: 'Member',
            key: 'member',
            render: (_: unknown, p: TopPlayer) => (
                <Flex vertical>
                    <Link to={`/members/${p.user_id}`}>{p.nickname || p.email || `#${p.user_id}`}</Link>
                    <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                        #{p.user_id}
                        {p.email && ` · ${p.email}`}
                    </Typography.Text>
                </Flex>
            ),
        },
        { title: 'Bets', dataIndex: 'bets', align: right, render: money },
        { title: 'Wins', dataIndex: 'wins', align: right, render: money },
        {
            title: 'GGR',
            dataIndex: 'ggr',
            align: right,
            render: (c: number) => (
                <Typography.Text type={c < 0 ? 'danger' : undefined} className="nowrap amount">
                    {signedCredits(c)}
                </Typography.Text>
            ),
        },
        { title: 'Rounds', dataIndex: 'rounds', align: right, render: count },
    ];

    return (
        <Flex vertical gap={16}>
            <Flex justify="space-between" align="center" wrap gap={12}>
                <Typography.Title level={3} style={{ margin: 0 }}>
                    Top players
                </Typography.Title>
                <Flex gap={8} wrap align="center">
                    <PeriodPicker value={period} onChange={setPeriod} groups={false} />
                    <Segmented options={sorts} value={sort} onChange={(v) => setSort(v as PlayerSort)} data-testid="sort" />
                    <Select
                        value={limit}
                        onChange={setLimit}
                        style={{ width: 100 }}
                        options={[20, 50, 100].map((n) => ({ value: n, label: `Top ${n}` }))}
                    />
                    <Button icon={<ReloadOutlined />} aria-label="Reload" onClick={() => void players.refetch()} />
                </Flex>
            </Flex>
            {players.error && <Typography.Text type="danger">{errorText(players.error)}</Typography.Text>}
            <Card
                size="small"
                title={`By ${sorts.find((s) => s.value === sort)!.label}, ${range.from} to ${range.to}`}
                extra={<ExportButton report="players" query={{ ...range, sort, limit }} disabled={!players.data?.length} />}
            >
                <Table<TopPlayer>
                    rowKey="user_id"
                    size="small"
                    columns={columns}
                    dataSource={players.data}
                    loading={players.isLoading}
                    scroll={{ x: 700 }}
                    pagination={false}
                    data-testid="players-table"
                />
            </Card>
            <Typography.Text type="secondary">GGR is what the house kept from the player: positive when the player lost.</Typography.Text>
        </Flex>
    );
}
