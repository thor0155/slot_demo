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

const statuses: Record<RequestStatus, { label: string; color: string }> = {
    pending: { label: 'Pending', color: 'gold' },
    approving: { label: 'Approving', color: 'processing' },
    approved: { label: 'Approved', color: 'green' },
    rejected: { label: 'Rejected', color: 'red' },
    expired: { label: 'Expired', color: 'default' },
};

type Filter = NonNullable<ApprovalQuery['status']>;

const filters: { value: Filter; label: string }[] = [
    { value: 'pending', label: 'Pending' },
    { value: 'approved', label: 'Approved' },
    { value: 'rejected', label: 'Rejected' },
    { value: 'expired', label: 'Expired' },
    { value: 'all', label: 'All' },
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
    const refresh = useRefresh();
    const approve = useMutation({
        mutationFn: () => api.approveRequest(request.id),
        onSuccess: (r) => {
            message.success(`Approved: ${signedCredits(r.amount)} credits for ${r.member_email}`);
            refresh();
        },
        // a failed approval (say the balance is too low now) leaves it pending
        onError: refresh,
    });
    return (
        <Modal
            open
            title="Approve the adjustment"
            okText="Approve"
            okButtonProps={{ danger: request.amount < 0 }}
            onOk={() => approve.mutate(undefined, { onSuccess: onClose })}
            {...lockWhile(approve.isPending, onClose)}
        >
            {approve.error && <Alert type="error" showIcon title={errorText(approve.error)} style={{ marginBottom: 12 }} />}
            <Flex vertical gap={8} data-testid="approve-review">
                <Typography.Text>
                    <Change r={request} /> credits ({request.kind === 'bonus' ? 'bonus' : 'correction'}) for{' '}
                    <Link to={`/members/${request.member_id}`}>{request.member_email}</Link>
                </Typography.Text>
                <Typography.Text>
                    Asked by {request.requested_by_email}: “{request.reason}”
                </Typography.Text>
                <Typography.Text type="secondary">The money moves now; the adjustment goes to the ledger and the audit log under your name.</Typography.Text>
            </Flex>
        </Modal>
    );
}

/** Rejects a request, or withdraws one's own: with a reason, for the audit log. */
function RejectDialog({ request, own, onClose }: { request: AdjustRequest; own: boolean; onClose: () => void }) {
    const { api } = useServices();
    const { message } = App.useApp();
    const refresh = useRefresh();
    const [form] = Form.useForm<{ reason: string }>();
    const reject = useMutation({
        mutationFn: (reason: string) => api.rejectRequest(request.id, reason),
        onSuccess: () => {
            message.success(own ? 'Request withdrawn' : 'Request rejected');
            refresh();
        },
    });
    return (
        <Modal
            open
            title={own ? 'Withdraw your request' : 'Reject the adjustment'}
            okText={own ? 'Withdraw' : 'Reject'}
            okButtonProps={{ danger: true }}
            onOk={() => form.submit()}
            {...lockWhile(reject.isPending, onClose)}
        >
            <Typography.Paragraph type="secondary">
                <Change r={request} /> credits for {request.member_email}: no money moves.
            </Typography.Paragraph>
            {reject.error && <Alert type="error" showIcon title={errorText(reject.error)} style={{ marginBottom: 12 }} />}
            <Form form={form} layout="vertical" requiredMark={false} onFinish={(v) => reject.mutate(v.reason.trim(), { onSuccess: onClose })}>
                <Form.Item name="reason" label="Reason" rules={reasonRule}>
                    <Input.TextArea rows={2} maxLength={255} autoFocus />
                </Form.Item>
            </Form>
        </Modal>
    );
}

export default function Approvals() {
    const { api } = useServices();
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
                <Tooltip title="An approval did not finish; approving again moves the money once.">
                    <Button size="small" icon={<CheckOutlined />} onClick={() => setDialog({ kind: 'approve', request: r })}>
                        Approve again
                    </Button>
                </Tooltip>
            );
        }
        if (r.status !== 'pending') return null;
        if (own) {
            return (
                <Button size="small" icon={<RollbackOutlined />} onClick={() => setDialog({ kind: 'reject', request: r })}>
                    Withdraw
                </Button>
            );
        }
        // a bonus-only role (finance) decides bonuses only: the backend checks it anyway
        if (r.kind === 'correction' && !canCorrect) {
            return <Typography.Text type="secondary">Corrections only</Typography.Text>;
        }
        return (
            <Space>
                <Button size="small" type="primary" icon={<CheckOutlined />} onClick={() => setDialog({ kind: 'approve', request: r })}>
                    Approve
                </Button>
                <Button size="small" danger icon={<CloseOutlined />} onClick={() => setDialog({ kind: 'reject', request: r })}>
                    Reject
                </Button>
            </Space>
        );
    };

    const columns = [
        { title: 'Asked', dataIndex: 'created_at', render: (v: string) => <span className="nowrap">{dateTime(v)}</span> },
        { title: 'Member', dataIndex: 'member_email', render: (e: string, r: AdjustRequest) => <Link to={`/members/${r.member_id}`}>{e}</Link> },
        { title: 'Kind', dataIndex: 'kind', render: (k: string) => (k === 'bonus' ? 'Bonus' : 'Correction') },
        { title: 'Credits', dataIndex: 'amount', align: 'right' as const, render: (_: number, r: AdjustRequest) => <Change r={r} /> },
        { title: 'Reason', dataIndex: 'reason', ellipsis: true },
        { title: 'Asked by', dataIndex: 'requested_by_email' },
        {
            title: 'Status',
            dataIndex: 'status',
            render: (s: RequestStatus, r: AdjustRequest) => {
                const tag = <Tag color={statuses[s]?.color}>{statuses[s]?.label ?? s}</Tag>;
                if (r.decided_by_email) {
                    return (
                        <Tooltip title={`${r.decided_by_email}, ${dateTime(r.decided_at)}${r.decision_reason ? `: ${r.decision_reason}` : ''}`}>{tag}</Tooltip>
                    );
                }
                return tag;
            },
        },
        {
            title: 'Expires',
            dataIndex: 'expires_at',
            render: (v: string, r: AdjustRequest) => (r.status === 'pending' || r.status === 'expired' ? <span className="nowrap">{dateTime(v)}</span> : '—'),
        },
        { title: '', key: 'actions', render: (_: unknown, r: AdjustRequest) => actions(r) },
    ];

    return (
        <Flex vertical gap={16}>
            <Typography.Title level={3} style={{ margin: 0 }}>
                Approvals
            </Typography.Title>
            <Typography.Text type="secondary">
                An adjustment over the threshold waits here: another admin who could make it approves it, and only that moves the money. A request expires
                unanswered.
            </Typography.Text>
            <Card
                size="small"
                extra={
                    <Flex gap={8} wrap>
                        <Segmented
                            value={status}
                            options={filters}
                            onChange={(s) => {
                                setStatus(s as Filter);
                                setPage({ ...page, page: 1 });
                            }}
                        />
                        <Button icon={<ReloadOutlined />} onClick={() => void list.refetch()} aria-label="Refresh" />
                    </Flex>
                }
            >
                {list.error && <Alert type="error" showIcon title={errorText(list.error)} style={{ marginBottom: 12 }} />}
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
