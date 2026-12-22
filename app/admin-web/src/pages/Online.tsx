import { DisconnectOutlined, ReloadOutlined } from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import { Button, Card, Flex, Statistic, Table, Tooltip, Typography } from 'antd';
import { useState } from 'react';
import { Link } from 'react-router';
import type { Member, MemberStatus } from '../api/admin';
import { useCan, useServices } from '../context';
import { dateTime, errorText } from '../format';
import { useI18n } from '../i18n';
import KickDialog from './KickDialog';
import { MemberStatusBadge } from './Members';

/** How often the list refreshes itself while open. */
const refreshEvery = 15_000;

/** Members with a game session open, across every game node. */
export default function Online() {
    const { api } = useServices();
    const { t } = useI18n();
    const canKick = useCan('members.kick');
    const [page, setPage] = useState({ page: 1, size: 20 });
    const [kicking, setKicking] = useState<Member | null>(null);
    const list = useQuery({ queryKey: ['online', page], queryFn: () => api.online(page.page, page.size), refetchInterval: refreshEvery });

    const columns = [
        {
            title: t('common.member'),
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
        { title: t('common.id'), dataIndex: 'id', render: (id: string) => <Typography.Text type="secondary">#{id}</Typography.Text> },
        { title: t('common.status'), dataIndex: 'status', render: (s: MemberStatus) => <MemberStatusBadge status={s} /> },
        { title: t('common.lastSignIn'), dataIndex: 'last_login_at', render: (v: string | null) => <span className="nowrap">{dateTime(v)}</span> },
        ...(canKick
            ? [
                  {
                      title: t('common.actions'),
                      key: 'actions',
                      render: (_: unknown, m: Member) => (
                          <Tooltip title={t('kick.ok')}>
                              <Button type="text" danger icon={<DisconnectOutlined />} onClick={() => setKicking(m)} aria-label={t('kick.title', { email: m.email })} />
                          </Tooltip>
                      ),
                  },
              ]
            : []),
    ];

    return (
        <Card
            title={t('nav.online')}
            extra={
                <Flex align="center" gap={16}>
                    <Statistic value={list.data?.page.total ?? 0} suffix={t('online.suffix')} styles={{ content: { fontSize: 18 } }} data-testid="online-count" />
                    <Button icon={<ReloadOutlined />} onClick={() => void list.refetch()} aria-label={t('common.reload')} />
                </Flex>
            }
        >
            <Typography.Paragraph type="secondary">{t('online.hint', { n: refreshEvery / 1000 })}</Typography.Paragraph>
            {list.error && <Typography.Text type="danger">{errorText(t, list.error)}</Typography.Text>}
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
