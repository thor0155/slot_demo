import { ReloadOutlined, SearchOutlined } from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import { Button, Card, Descriptions, Flex, Form, Input, Select, Table, Tag, Typography } from 'antd';
import { useState } from 'react';
import type { AuditLog, AuditQuery } from '../api/admin';
import { useServices } from '../context';
import { dateTime } from '../format';
import { useI18n, type MessageKey } from '../i18n';

const actions: Record<string, { label: MessageKey; color: string }> = {
    'auth.login': { label: 'audit.action.auth.login', color: 'default' },
    'self.password_change': { label: 'audit.action.self.password_change', color: 'blue' },
    'admin.create': { label: 'audit.action.admin.create', color: 'green' },
    'admin.update': { label: 'audit.action.admin.update', color: 'gold' },
    'admin.totp_reset': { label: 'audit.action.admin.totp_reset', color: 'red' },
    'admin.password_reset': { label: 'audit.action.admin.password_reset', color: 'red' },
    'admin.step_up': { label: 'audit.action.admin.step_up', color: 'default' },
    'member.status': { label: 'audit.action.member.status', color: 'volcano' },
    'wallet.adjust': { label: 'audit.action.wallet.adjust', color: 'magenta' },
    'wallet.adjust_request': { label: 'audit.action.wallet.adjust_request', color: 'magenta' },
    'wallet.adjust_reject': { label: 'audit.action.wallet.adjust_reject', color: 'magenta' },
    'member.kick': { label: 'audit.action.member.kick', color: 'orange' },
    'member.totp_reset': { label: 'audit.action.member.totp_reset', color: 'red' },
    'game.put': { label: 'audit.action.game.put', color: 'cyan' },
    'game.icon': { label: 'audit.action.game.icon', color: 'cyan' },
    'game.delete': { label: 'audit.action.game.delete', color: 'red' },
    'announcement.create': { label: 'audit.action.announcement.create', color: 'purple' },
    'announcement.update': { label: 'audit.action.announcement.update', color: 'purple' },
    'announcement.delete': { label: 'audit.action.announcement.delete', color: 'purple' },
    'report.export': { label: 'audit.action.report.export', color: 'gold' },
    'recon.start': { label: 'audit.action.recon.start', color: 'gold' },
    'recon.resolve': { label: 'audit.action.recon.resolve', color: 'gold' },
};

function ActionTag({ action }: { action: string }) {
    const { t } = useI18n();
    const a = actions[action];
    return <Tag color={a?.color}>{a ? t(a.label) : action}</Tag>;
}

/** before → after, one row per field that changed. */
function Changes({ log }: { log: AuditLog }) {
    const { t } = useI18n();
    const keys = [...new Set([...Object.keys(log.before ?? {}), ...Object.keys(log.after ?? {})])];
    if (!keys.length) return <Typography.Text type="secondary">{t('audit.noValues')}</Typography.Text>;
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
    const { t } = useI18n();
    const [query, setQuery] = useState<AuditQuery>({ page: 1, size: 20 });
    const logs = useQuery({ queryKey: ['audit', query], queryFn: () => api.auditLogs(query) });

    const columns = [
        { title: t('common.time'), dataIndex: 'created_at', render: (v: string) => <span className="nowrap">{dateTime(v)}</span> },
        { title: t('audit.admin'), dataIndex: 'admin_email' },
        { title: t('audit.action'), dataIndex: 'action', render: (a: string) => <ActionTag action={a} /> },
        { title: t('audit.target'), key: 'target', render: (_: unknown, l: AuditLog) => `${l.target_type} #${l.target_id}` },
        { title: t('common.reason'), dataIndex: 'reason', render: (r: string) => r || <Typography.Text type="secondary">—</Typography.Text> },
        { title: 'IP', dataIndex: 'ip' },
    ];

    return (
        <Card title={t('nav.auditLogs')} extra={<Button icon={<ReloadOutlined />} onClick={() => void logs.refetch()} aria-label={t('common.reload')} />}>
            <Form
                layout="inline"
                onFinish={(v: { action?: string; target_id?: string }) => setQuery({ page: 1, size: query.size, action: v.action, target_id: v.target_id?.trim() })}
                style={{ marginBottom: 16, rowGap: 8 }}
            >
                <Form.Item name="action">
                    <Select
                        allowClear
                        placeholder={t('audit.anyAction')}
                        style={{ width: 200 }}
                        options={Object.entries(actions).map(([value, a]) => ({ value, label: t(a.label) }))}
                    />
                </Form.Item>
                <Form.Item name="target_id">
                    <Input placeholder={t('audit.targetId')} allowClear style={{ width: 160 }} />
                </Form.Item>
                <Button type="primary" htmlType="submit" icon={<SearchOutlined />}>
                    {t('common.search')}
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
