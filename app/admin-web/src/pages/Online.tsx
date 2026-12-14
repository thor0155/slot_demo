import { DisconnectOutlined, ReloadOutlined } from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import { Button, Card, Flex, Statistic, Table, Tooltip, Typography } from 'antd';
import { useState } from 'react';
import { Link } from 'react-router';
import type { Member, MemberStatus } from '../api/admin';
import { useCan, useServices } from '../context';
import { dateTime, errorText } from '../format';
import KickDialog from './KickDialog';
import { MemberStatusBadge } from './Members';

/** How often the list refreshes itself while open. */
const refreshEvery = 15_000;

/** Members with a game session open, across every game node. */
export default function Online() {
    const { api } = useServices();
    const canKick = useCan('members.kick');
    const [page, setPage] = useState({ page: 1, size: 20 });
    const [kicking, setKicking] = useState<Member | null>(null);
    const list = useQuery({ queryKey: ['online', page], queryFn: () => api.online(page.page, page.size), refetchInterval: refreshEvery });

    const columns = [
        {
            title: 'Member',
            key: 'member',
            render: (_: unknown, m: Member) => (
                <Flex vertical>
                    <Link to={`/members/${m.id}`}>
                        <Typography.Text strong>{m.nickname || '—'}</Typography.Text>
                    </Link>
                    <Typography.Text type="secondary">{m.email}</Typography.Text>
                </Flex>
            ),
        },
        { title: 'Id', dataIndex: 'id', render: (id: string) => <Typography.Text type="secondary">#{id}</Typography.Text> },
        { title: 'Status', dataIndex: 'status', render: (s: MemberStatus) => <MemberStatusBadge status={s} /> },
        { title: 'Last sign-in', dataIndex: 'last_login_at', render: (v: string | null) => <span className="nowrap">{dateTime(v)}</span> },
        ...(canKick
            ? [
                  {
                      title: 'Actions',
                      key: 'actions',
                      render: (_: unknown, m: Member) => (
                          <Tooltip title="Kick">
                              <Button type="text" danger icon={<DisconnectOutlined />} onClick={() => setKicking(m)} aria-label={`Kick ${m.email}`} />
                          </Tooltip>
                      ),
                  },
              ]
            : []),
    ];

    return (
        <Card
            title="Online players"
            extra={
                <Flex align="center" gap={16}>
                    <Statistic value={list.data?.page.total ?? 0} suffix="online" styles={{ content: { fontSize: 18 } }} data-testid="online-count" />
                    <Button icon={<ReloadOutlined />} onClick={() => void list.refetch()} aria-label="Reload" />
                </Flex>
            }
        >
            <Typography.Paragraph type="secondary">Players connected to a game right now; the list refreshes every {refreshEvery / 1000} seconds.</Typography.Paragraph>
            {list.error && <Typography.Text type="danger">{errorText(list.error)}</Typography.Text>}
            <Table<Member>
                rowKey="id"
                columns={columns}
                dataSource={list.data?.items}
                loading={list.isLoading}
                scroll={{ x: 700 }}
                pagination={{
                    current: page.page,
                    pageSize: page.size,
                    total: list.data?.page.total,
                    showSizeChanger: true,
                    onChange: (p, size) => setPage({ page: p, size }),
                }}
                data-testid="online-table"
            />
            {kicking && <KickDialog member={kicking} onClose={() => setKicking(null)} />}
        </Card>
    );
}
