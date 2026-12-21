import { ReloadOutlined, SearchOutlined } from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import { Button, Card, Descriptions, Flex, Form, Input, Select, Table, Tag, Typography } from 'antd';
import { useState } from 'react';
import type { AuditLog, AuditQuery } from '../api/admin';
import { useServices } from '../context';
import { dateTime } from '../format';

const actions: Record<string, { label: string; color: string }> = {
    'auth.login': { label: 'Sign-in', color: 'default' },
    'self.password_change': { label: 'Password change', color: 'blue' },
    'admin.create': { label: 'Admin created', color: 'green' },
    'admin.update': { label: 'Admin changed', color: 'gold' },
    'admin.totp_reset': { label: '2FA reset', color: 'red' },
    'admin.password_reset': { label: 'Password reset (CLI)', color: 'red' },
    'admin.step_up': { label: 'Step-up (fresh 2FA code)', color: 'default' },
    'member.status': { label: 'Member ban/unban', color: 'volcano' },
    'wallet.adjust': { label: 'Wallet adjustment', color: 'magenta' },
    'wallet.adjust_request': { label: 'Adjustment requested', color: 'magenta' },
    'wallet.adjust_reject': { label: 'Adjustment rejected', color: 'magenta' },
    'member.kick': { label: 'Member kicked', color: 'orange' },
    'member.totp_reset': { label: 'Member 2FA reset', color: 'red' },
    'game.put': { label: 'Game saved', color: 'cyan' },
    'game.icon': { label: 'Game icon', color: 'cyan' },
    'game.delete': { label: 'Game removed', color: 'red' },
    'announcement.create': { label: 'Announcement added', color: 'purple' },
    'announcement.update': { label: 'Announcement changed', color: 'purple' },
    'announcement.delete': { label: 'Announcement deleted', color: 'purple' },
    'report.export': { label: 'Report exported', color: 'gold' },
    'recon.start': { label: 'Reconciliation started', color: 'gold' },
    'recon.resolve': { label: 'Issue resolved', color: 'gold' },
};

function ActionTag({ action }: { action: string }) {
    const a = actions[action];
    return <Tag color={a?.color}>{a?.label ?? action}</Tag>;
}

/** before → after, one row per field that changed. */
function Changes({ log }: { log: AuditLog }) {
    const keys = [...new Set([...Object.keys(log.before ?? {}), ...Object.keys(log.after ?? {})])];
    if (!keys.length) return <Typography.Text type="secondary">No values recorded.</Typography.Text>;
    const show = (v: unknown) => (v === undefined ? '—' : String(v));
    return (
        <Descriptions size="small" column={1} bordered>
            {keys.map((k) => (
                <Descriptions.Item key={k} label={k}>
                    <Typography.Text delete type="secondary">
                        {show(log.before?.[k])}
                    </Typography.Text>
                    {'  →  '}
                    <Typography.Text strong>{show(log.after?.[k])}</Typography.Text>
                </Descriptions.Item>
            ))}
        </Descriptions>
    );
}

/** Every write made by an admin, newest first (super admins). */
export default function AuditLogs() {
    const { api } = useServices();
    const [query, setQuery] = useState<AuditQuery>({ page: 1, size: 20 });
    const logs = useQuery({ queryKey: ['audit', query], queryFn: () => api.auditLogs(query) });

    const columns = [
        { title: 'Time', dataIndex: 'created_at', render: (v: string) => <span className="nowrap">{dateTime(v)}</span> },
        { title: 'Admin', dataIndex: 'admin_email' },
        { title: 'Action', dataIndex: 'action', render: (a: string) => <ActionTag action={a} /> },
        { title: 'Target', key: 'target', render: (_: unknown, l: AuditLog) => `${l.target_type} #${l.target_id}` },
        { title: 'Reason', dataIndex: 'reason', render: (r: string) => r || <Typography.Text type="secondary">—</Typography.Text> },
        { title: 'IP', dataIndex: 'ip' },
    ];

    return (
        <Card title="Audit log" extra={<Button icon={<ReloadOutlined />} onClick={() => void logs.refetch()} aria-label="Reload" />}>
            <Form
                layout="inline"
                onFinish={(v: { action?: string; target_id?: string }) => setQuery({ page: 1, size: query.size, action: v.action, target_id: v.target_id?.trim() })}
                style={{ marginBottom: 16, rowGap: 8 }}
            >
                <Form.Item name="action">
                    <Select
                        allowClear
                        placeholder="Any action"
                        style={{ width: 200 }}
                        options={Object.entries(actions).map(([value, a]) => ({ value, label: a.label }))}
                    />
                </Form.Item>
                <Form.Item name="target_id">
                    <Input placeholder="Target id" allowClear style={{ width: 160 }} />
                </Form.Item>
                <Button type="primary" htmlType="submit" icon={<SearchOutlined />}>
                    Search
                </Button>
            </Form>
            <Table<AuditLog>
                rowKey="id"
                columns={columns}
                dataSource={logs.data?.items}
                loading={logs.isLoading}
                scroll={{ x: 900 }}
                expandable={{ expandedRowRender: (l) => <Flex vertical gap={8}><Changes log={l} /></Flex>, rowExpandable: (l) => !!(l.before || l.after) }}
                pagination={{
                    current: query.page,
                    pageSize: query.size,
                    total: logs.data?.page.total,
                    onChange: (page, size) => setQuery({ ...query, page, size }),
                }}
                data-testid="audit-table"
            />
        </Card>
    );
}
