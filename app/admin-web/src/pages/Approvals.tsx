// Approvals: the wallet adjustments over the threshold, waiting for a
// second admin (docs/04-admin-service.md#two-person-approval).
import { CheckOutlined, CloseOutlined, ReloadOutlined, RollbackOutlined } from '@ant-design/icons';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Alert, App, Button, Card, Flex, Form, Input, Modal, Segmented, Space, Table, Tag, Tooltip, Typography } from 'antd';
import { useState } from 'react';
import { Link } from 'react-router';
import type { AdjustRequest, ApprovalQuery, RequestStatus } from '../api/admin';
import { useCan, useServices, useSession } from '../context';
import { lockWhile, reasonRule } from '../dialogs';
import { dateTime, errorText, signedCredits } from '../format';
import { useI18n, type MessageKey } from '../i18n';

const statuses: Record<RequestStatus, { label: MessageKey; color: string }> = {
    pending: { label: 'approvals.pending', color: 'gold' },
    approving: { label: 'approvals.approving', color: 'processing' },
    approved: { label: 'approvals.approved', color: 'green' },
    rejected: { label: 'approvals.rejected', color: 'red' },
    expired: { label: 'approvals.expired', color: 'default' },
};

type Filter = NonNullable<ApprovalQuery['status']>;

const filters: { value: Filter; label: MessageKey }[] = [
    { value: 'pending', label: 'approvals.pending' },
    { value: 'approved', label: 'approvals.approved' },
    { value: 'rejected', label: 'approvals.rejected' },
    { value: 'expired', label: 'approvals.expired' },
    { value: 'all', label: 'common.all' },
];

/** After a decision: the requests, and (approved) the member's wallet and records, are stale. */
function useRefresh() {
    const queries = useQueryClient();
    return () => {
        for (const key of ['approvals', 'member', 'members', 'ledger', 'audit']) void queries.invalidateQueries({ queryKey: [key] });
    };
}

function Change({ r }: { r: AdjustRequest }) {
    return (
        <Typography.Text strong type={r.amount > 0 ? 'success' : 'danger'} className="nowrap">
            {signedCredits(r.amount)}
        </Typography.Text>
    );
}

/** Approves after a look at the request: the money moves now (step-up). */
function ApproveDialog({ request, onClose }: { request: AdjustRequest; onClose: () => void }) {
    const { api } = useServices();
    const { message } = App.useApp();
    const { t } = useI18n();
    const refresh = useRefresh();
    const approve = useMutation({
        mutationFn: () => api.approveRequest(request.id),
        onSuccess: (r) => {
            message.success(t('approvals.approvedMsg', { amount: signedCredits(r.amount), email: r.member_email }));
            refresh();
        },
        // a failed approval (say the balance is too low now) leaves it pending
        onError: refresh,
    });
    return (
        <Modal
            open
            title={t('approvals.approveTitle')}
            okText={t('approvals.approve')}
            okButtonProps={{ danger: request.amount < 0 }}
            onOk={() => approve.mutate(undefined, { onSuccess: onClose })}
            {...lockWhile(approve.isPending, onClose)}
        >
            {approve.error && <Alert type="error" showIcon title={errorText(t, approve.error)} style={{ marginBottom: 12 }} />}
            <Flex vertical gap={8} data-testid="approve-review">
                <Typography.Text>
                    <Change r={request} /> {t('approvals.creditsFor', { kind: request.kind === 'bonus' ? t('common.bonus') : t('common.correction') })}{' '}
                    <Link to={`/members/${request.member_id}`}>{request.member_email}</Link>
                </Typography.Text>
                <Typography.Text>
                    {t('approvals.askedByReason', { email: request.requested_by_email, reason: request.reason })}
                </Typography.Text>
                <Typography.Text type="secondary">{t('approvals.approveHint')}</Typography.Text>
            </Flex>
        </Modal>
    );
}

/** Rejects a request, or withdraws one's own: with a reason, for the audit log. */
function RejectDialog({ request, own, onClose }: { request: AdjustRequest; own: boolean; onClose: () => void }) {
    const { api } = useServices();
    const { message } = App.useApp();
    const { t } = useI18n();
    const refresh = useRefresh();
    const [form] = Form.useForm<{ reason: string }>();
    const reject = useMutation({
        mutationFn: (reason: string) => api.rejectRequest(request.id, reason),
        onSuccess: () => {
            message.success(own ? t('approvals.withdrawn') : t('approvals.rejectedMsg'));
            refresh();
        },
    });
    return (
        <Modal
            open
            title={own ? t('approvals.withdrawTitle') : t('approvals.rejectTitle')}
            okText={own ? t('approvals.withdraw') : t('approvals.reject')}
            okButtonProps={{ danger: true }}
            onOk={() => form.submit()}
            {...lockWhile(reject.isPending, onClose)}
        >
            <Typography.Paragraph type="secondary">
                <Change r={request} /> {t('approvals.noMoney', { email: request.member_email })}
            </Typography.Paragraph>
            {reject.error && <Alert type="error" showIcon title={errorText(t, reject.error)} style={{ marginBottom: 12 }} />}
            <Form form={form} layout="vertical" requiredMark={false} onFinish={(v) => reject.mutate(v.reason.trim(), { onSuccess: onClose })}>
                <Form.Item name="reason" label={t('common.reason')} rules={reasonRule(t)}>
                    <Input.TextArea rows={2} maxLength={255} autoFocus />
                </Form.Item>
            </Form>
        </Modal>
    );
}

export default function Approvals() {
    const { api } = useServices();
    const { t } = useI18n();
    const me = useSession((s) => s.admin?.id);
    const canCorrect = useCan('wallet.adjust');
    const [status, setStatus] = useState<Filter>('pending');
    const [page, setPage] = useState({ page: 1, size: 20 });
    const [dialog, setDialog] = useState<{ kind: 'approve' | 'reject'; request: AdjustRequest } | null>(null);
    const q = { ...page, status };
    const list = useQuery({ queryKey: ['approvals', q], queryFn: () => api.approvals(q) });

    const actions = (r: AdjustRequest) => {
        const own = r.requested_by === me;
        // approving: the outcome of an approval is unknown (the money may
        // have moved); it is approved again, with its key, never rejected
        if (r.status === 'approving') {
            return own ? null : (
                <Tooltip title={t('approvals.againHint')}>
                    <Button size="small" icon={<CheckOutlined />} onClick={() => setDialog({ kind: 'approve', request: r })}>
                        {t('approvals.again')}
                    </Button>
                </Tooltip>
            );
        }
        if (r.status !== 'pending') return null;
        if (own) {
            return (
                <Button size="small" icon={<RollbackOutlined />} onClick={() => setDialog({ kind: 'reject', request: r })}>
                    {t('approvals.withdraw')}
                </Button>
            );
        }
        // a bonus-only role (finance) decides bonuses only: the backend checks it anyway
        if (r.kind === 'correction' && !canCorrect) {
            return <Typography.Text type="secondary">{t('approvals.correctionsOnly')}</Typography.Text>;
        }
        return (
            <Space>
                <Button size="small" type="primary" icon={<CheckOutlined />} onClick={() => setDialog({ kind: 'approve', request: r })}>
                    {t('approvals.approve')}
                </Button>
                <Button size="small" danger icon={<CloseOutlined />} onClick={() => setDialog({ kind: 'reject', request: r })}>
                    {t('approvals.reject')}
                </Button>
            </Space>
        );
    };

    const columns = [
        { title: t('approvals.asked'), dataIndex: 'created_at', render: (v: string) => <span className="nowrap">{dateTime(v)}</span> },
        { title: t('common.member'), dataIndex: 'member_email', render: (e: string, r: AdjustRequest) => <Link to={`/members/${r.member_id}`}>{e}</Link> },
        { title: t('common.kind'), dataIndex: 'kind', render: (k: string) => (k === 'bonus' ? t('common.bonus') : t('common.correction')) },
        { title: t('common.credits'), dataIndex: 'amount', align: 'right' as const, render: (_: number, r: AdjustRequest) => <Change r={r} /> },
        { title: t('common.reason'), dataIndex: 'reason', ellipsis: true },
        { title: t('approvals.askedBy'), dataIndex: 'requested_by_email' },
        {
            title: t('common.status'),
            dataIndex: 'status',
            render: (s: RequestStatus, r: AdjustRequest) => {
                const tag = <Tag color={statuses[s]?.color}>{statuses[s] ? t(statuses[s].label) : s}</Tag>;
                if (r.decided_by_email) {
                    return (
                        <Tooltip title={`${r.decided_by_email}, ${dateTime(r.decided_at)}${r.decision_reason ? `: ${r.decision_reason}` : ''}`}>{tag}</Tooltip>
                    );
                }
                return tag;
            },
        },
        {
            title: t('approvals.expires'),
            dataIndex: 'expires_at',
            render: (v: string, r: AdjustRequest) => (r.status === 'pending' || r.status === 'expired' ? <span className="nowrap">{dateTime(v)}</span> : '—'),
        },
        { title: '', key: 'actions', render: (_: unknown, r: AdjustRequest) => actions(r) },
    ];

    return (
        <Flex vertical gap={16}>
            <Typography.Title level={3} style={{ margin: 0 }}>
                {t('nav.approvals')}
            </Typography.Title>
            <Typography.Text type="secondary">{t('approvals.hint')}</Typography.Text>
            <Card
                size="small"
                extra={
                    <Flex gap={8} wrap>
                        <Segmented
                            value={status}
                            options={filters.map((f) => ({ value: f.value, label: t(f.label) }))}
                            onChange={(s) => {
                                setStatus(s as Filter);
                                setPage({ ...page, page: 1 });
                            }}
                        />
                        <Button icon={<ReloadOutlined />} onClick={() => void list.refetch()} aria-label={t('common.reload')} />
                    </Flex>
                }
            >
                {list.error && <Alert type="error" showIcon title={errorText(t, list.error)} style={{ marginBottom: 12 }} />}
                <Table<AdjustRequest>
                    rowKey="id"
                    size="middle"
                    columns={columns}
                    dataSource={list.data?.items ?? []}
                    loading={list.isLoading}
                    scroll={{ x: 1000 }}
                    pagination={{
                        current: page.page,
                        pageSize: page.size,
                        total: list.data?.page.total ?? 0,
                        showSizeChanger: true,
                        onChange: (p, size) => setPage({ page: size === page.size ? p : 1, size }),
                    }}
                />
            </Card>
            {dialog?.kind === 'approve' && <ApproveDialog request={dialog.request} onClose={() => setDialog(null)} />}
            {dialog?.kind === 'reject' && <RejectDialog request={dialog.request} own={dialog.request.requested_by === me} onClose={() => setDialog(null)} />}
        </Flex>
    );
}
