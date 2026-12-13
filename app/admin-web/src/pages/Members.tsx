import { ReloadOutlined, SearchOutlined } from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import { Badge, Button, Card, Flex, Form, Input, Select, Space, Table, Tag, Typography } from 'antd';
import { useState } from 'react';
import { Link, useNavigate } from 'react-router';
import type { Member, MemberQuery, MemberStatus } from '../api/admin';
import { useServices } from '../context';
import { dateTime, errorText } from '../format';

export const memberStatuses: Record<MemberStatus, { label: string; badge: 'success' | 'error' | 'default' }> = {
    active: { label: 'Active', badge: 'success' },
    banned: { label: 'Banned', badge: 'error' },
    pending: { label: 'Not verified', badge: 'default' },
};

export function MemberStatusBadge({ status }: { status: MemberStatus }) {
    const s = memberStatuses[status];
    return <Badge className="nowrap" status={s?.badge ?? 'default'} text={s?.label ?? status} />;
}

/** Players: search by email or nickname, filter by status. */
export default function Members() {
    const { api } = useServices();
    const navigate = useNavigate();
    const [query, setQuery] = useState<MemberQuery>({ page: 1, size: 20 });
    const list = useQuery({ queryKey: ['members', query], queryFn: () => api.members(query) });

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
        { title: '2FA', dataIndex: 'totp_enabled', render: (on: boolean) => (on ? <Tag color="green">On</Tag> : <Tag>Off</Tag>) },
        { title: 'Last sign-in', dataIndex: 'last_login_at', render: (v: string | null) => <span className="nowrap">{dateTime(v)}</span> },
        { title: 'Joined', dataIndex: 'created_at', render: (v: string) => <span className="nowrap">{dateTime(v)}</span> },
    ];

    return (
        <Card title="Members" extra={<Button icon={<ReloadOutlined />} onClick={() => void list.refetch()} aria-label="Reload" />}>
            <Form
                layout="inline"
                onFinish={(v: { keyword?: string; status?: MemberStatus }) => setQuery({ page: 1, size: query.size, keyword: v.keyword?.trim(), status: v.status })}
                style={{ marginBottom: 16, rowGap: 8 }}
            >
                <Form.Item name="keyword">
                    <Input placeholder="Email or nickname" allowClear style={{ width: 240 }} />
                </Form.Item>
                <Form.Item name="status">
                    <Select allowClear placeholder="Any status" style={{ width: 160 }} options={Object.entries(memberStatuses).map(([value, s]) => ({ value, label: s.label }))} />
                </Form.Item>
                <Space>
                    <Button type="primary" htmlType="submit" icon={<SearchOutlined />}>
                        Search
                    </Button>
                </Space>
            </Form>
            {list.error && <Typography.Text type="danger">{errorText(list.error)}</Typography.Text>}
            <Table<Member>
                rowKey="id"
                columns={columns}
                dataSource={list.data?.items}
                loading={list.isLoading}
                scroll={{ x: 900 }}
                onRow={(m) => ({ onDoubleClick: () => navigate(`/members/${m.id}`) })}
                pagination={{
                    current: query.page,
                    pageSize: query.size,
                    total: list.data?.page.total,
                    showSizeChanger: true,
                    onChange: (page, size) => setQuery({ ...query, page, size }),
                }}
                data-testid="members-table"
            />
        </Card>
    );
}
