// Reconciliation: payment's runs, a run's issues side by side (ours and
// theirs), starting a run and resolving an issue
// (docs/12-accounting.md#reconciliation).
import { ArrowLeftOutlined, PlayCircleOutlined, ReloadOutlined } from '@ant-design/icons';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Alert, App, Button, Card, DatePicker, Descriptions, Empty, Flex, Form, Input, Modal, Result, Segmented, Select, Table, Tag, Typography } from 'antd';
import dayjs, { type Dayjs } from 'dayjs';
import { useState } from 'react';
import { Link, useNavigate, useParams } from 'react-router';
import type { ItemStatus, ReconItem, ReconKind, ReconRun, RunStatus } from '../api/admin';
import { ApiError } from '../api/errors';
import { useServices } from '../context';
import { lockWhile } from '../dialogs';
import { credits, dateTime, errorText } from '../format';
import { count, DAY } from './reports';

export const kinds: Record<ReconKind, { label: string; detail: string }> = {
    provider: { label: 'Provider', detail: "The provider's statement against the orders paid here" },
    platform: { label: 'Platform', detail: "The orders credited here against platform's deposits" },
};

const runStatuses: Record<RunStatus, { label: string; color: string }> = {
    running: { label: 'Running', color: 'processing' },
    done: { label: 'Done', color: 'success' },
    failed: { label: 'Failed', color: 'error' },
};

const itemStatuses: Record<ItemStatus, { label: string; color: string }> = {
    open: { label: 'Open', color: 'red' },
    resolved: { label: 'Resolved', color: 'green' },
    cleared: { label: 'Cleared', color: 'default' },
};

/** What each issue means, in plain words. */
export const issues: Record<string, { label: string; detail: string }> = {
    not_paid_here: { label: 'Charged, not paid here', detail: 'The provider charged the player, but the order is not paid here.' },
    not_on_statement: { label: 'Not on the statement', detail: 'The order is paid here, but the provider has no such charge.' },
    amount_differs: { label: 'Amounts differ', detail: 'The provider charged another amount than the order.' },
    no_deposit: { label: 'Credited, no deposit', detail: 'The order is credited here, but platform has no deposit for it.' },
    no_credited_order: { label: 'Deposit, no order', detail: 'Platform has a deposit for an order that is not credited here.' },
    credits_differ: { label: 'Credits differ', detail: 'Platform deposited other credits than the order.' },
    not_credited: { label: 'Paid, not credited', detail: 'The order was paid over an hour ago and is still not credited.' },
};

function StartedBy({ by }: { by: string }) {
    if (by === 'schedule') return <Tag>Schedule</Tag>;
    return <Typography.Text>{by.replace(/^admin:/, 'Admin #')}</Typography.Text>;
}

/** Starts a run of a day and kind, then opens it. */
function StartRun() {
    const { api } = useServices();
    const navigate = useNavigate();
    const { message } = App.useApp();
    const start = useMutation({
        mutationFn: (v: { day: Dayjs; kind: ReconKind }) => api.startRecon(v.day.format(DAY), v.kind),
        onSuccess: (run) => navigate(`/reconciliation/${run.id}`),
        onError: (err) =>
            message.error(err instanceof ApiError && err.status === 409 ? 'A run of that day and kind is under way: open it from the list.' : errorText(err)),
    });
    return (
        <Form layout="inline" initialValues={{ day: dayjs().subtract(1, 'day'), kind: 'provider' }} onFinish={(v) => start.mutate(v)} style={{ rowGap: 8 }}>
            <Form.Item name="day" rules={[{ required: true }]}>
                <DatePicker allowClear={false} disabledDate={(d) => d.isAfter(dayjs(), 'day')} />
            </Form.Item>
            <Form.Item name="kind">
                <Select style={{ width: 140 }} options={Object.entries(kinds).map(([value, k]) => ({ value, label: k.label }))} />
            </Form.Item>
            <Button type="primary" htmlType="submit" icon={<PlayCircleOutlined />} loading={start.isPending} data-testid="start-run">
                Start a run
            </Button>
        </Form>
    );
}

export default function Reconciliation() {
    const { api } = useServices();
    const [kind, setKind] = useState<ReconKind | undefined>();
    const [range, setRange] = useState<[Dayjs, Dayjs] | null>(null);
    const [page, setPage] = useState({ page: 1, size: 20 });
    const q = { ...page, kind, from: range?.[0].format(DAY), to: range?.[1].format(DAY) };
    const runs = useQuery({
        queryKey: ['recon-runs', q],
        queryFn: () => api.reconRuns(q),
        // a run under way finishes within minutes
        refetchInterval: (query) => (query.state.data?.items.some((r) => r.status === 'running') ? 2000 : false),
    });

    const columns = [
        { title: 'Day', dataIndex: 'day', render: (d: string, r: ReconRun) => <Link to={`/reconciliation/${r.id}`}>{d}</Link> },
        { title: 'Kind', dataIndex: 'kind', render: (k: ReconKind) => kinds[k]?.label ?? k },
        { title: 'Status', dataIndex: 'status', render: (s: RunStatus) => <Tag color={runStatuses[s]?.color}>{runStatuses[s]?.label ?? s}</Tag> },
        { title: 'Matched', dataIndex: 'matched', align: 'right' as const, render: count },
        {
            title: 'Issues',
            dataIndex: 'issues',
            align: 'right' as const,
            render: (n: number) => (n > 0 ? <Typography.Text type="danger" strong>{count(n)}</Typography.Text> : count(n)),
        },
        { title: 'Cleared', dataIndex: 'cleared', align: 'right' as const, render: count },
        { title: 'Started by', dataIndex: 'started_by', render: (b: string) => <StartedBy by={b} /> },
        { title: 'Started', dataIndex: 'started_at', render: (v: string) => <span className="nowrap">{dateTime(v)}</span> },
        { title: 'Run', dataIndex: 'id', render: (id: string) => <Link to={`/reconciliation/${id}`}>#{id}</Link> },
    ];

    return (
        <Flex vertical gap={16}>
            <Typography.Title level={3} style={{ margin: 0 }}>
                Reconciliation
            </Typography.Title>
            <Card size="small" title="Start a run">
                <Flex vertical gap={8}>
                    <StartRun />
                    <Typography.Text type="secondary">
                        A run checks every record of the day; it also reads the day before and after, so a payment over midnight is matched. Runs of yesterday start by themselves
                        every night.
                    </Typography.Text>
                </Flex>
            </Card>
            <Card
                size="small"
                title="Runs"
                extra={
                    <Flex gap={8} wrap>
                        <Select
                            allowClear
                            placeholder="Any kind"
                            style={{ width: 140 }}
                            value={kind}
                            onChange={(k) => {
                                setKind(k);
                                setPage({ ...page, page: 1 });
                            }}
                            options={Object.entries(kinds).map(([value, k]) => ({ value, label: k.label }))}
                        />
                        <DatePicker.RangePicker
                            value={range}
                            onChange={(r) => {
                                setRange(r?.[0] && r[1] ? [r[0], r[1]] : null);
                                setPage({ ...page, page: 1 });
                            }}
                        />
                        <Button icon={<ReloadOutlined />} aria-label="Reload" onClick={() => void runs.refetch()} />
                    </Flex>
                }
            >
                {runs.error && <Typography.Text type="danger">{errorText(runs.error)}</Typography.Text>}
                <Table<ReconRun>
                    rowKey="id"
                    size="small"
                    columns={columns}
                    dataSource={runs.data?.items}
                    loading={runs.isLoading}
                    scroll={{ x: 1000 }}
                    pagination={{
                        current: page.page,
                        pageSize: page.size,
                        total: runs.data?.page.total,
                        showSizeChanger: true,
                        onChange: (p, s) => setPage({ page: p, size: s }),
                    }}
                    data-testid="runs-table"
                />
            </Card>
        </Flex>
    );
}

/** A field of a record, in its unit: credits are cents, order amounts TWD. */
function field(kind: ReconKind, side: 'ours' | 'theirs', key: string, v: unknown): React.ReactNode {
    if (v === null || v === undefined || v === '') return '—';
    if (typeof v === 'number') {
        if (key === 'credits' || (kind === 'platform' && side === 'theirs' && key === 'amount')) return `${credits(v)} credits`;
        if (key === 'amount') return `TWD ${v.toLocaleString('en-US')}`;
        return String(v);
    }
    if (typeof v === 'string' && key.endsWith('_at')) return dateTime(v);
    if (key === 'user_id') return <Link to={`/members/${String(v)}`}>#{String(v)}</Link>;
    return String(v);
}

const fieldLabels: Record<string, string> = {
    order_id: 'Order',
    user_id: 'Member',
    trade_no: 'Trade',
    ledger_id: 'Ledger entry',
    charged_at: 'Charged',
    paid_at: 'Paid',
    credited_at: 'Credited',
    created_at: 'Created',
};

/** A field name as a label: trade_no → "Trade no". */
const label = (k: string) => k.charAt(0).toUpperCase() + k.slice(1).replace(/_/g, ' ');

/** One side's record of an issue; none when the side has no such record. */
function SideRecord({ kind, side, rec }: { kind: ReconKind; side: 'ours' | 'theirs'; rec: Record<string, unknown> | null }) {
    if (!rec) return <Typography.Text type="secondary">No record</Typography.Text>;
    return (
        <Descriptions size="small" column={1} colon={false} className="record">
            {Object.entries(rec).map(([k, v]) => (
                <Descriptions.Item key={k} label={fieldLabels[k] ?? label(k)}>
                    {field(kind, side, k, v)}
                </Descriptions.Item>
            ))}
        </Descriptions>
    );
}

/** Resolves an open issue with a note, which goes to payment and the audit log. */
function ResolveDialog({ item, onClose }: { item: ReconItem; onClose: () => void }) {
    const { api } = useServices();
    const { message } = App.useApp();
    const client = useQueryClient();
    const [form] = Form.useForm<{ note: string }>();
    const resolve = useMutation({
        mutationFn: (note: string) => api.resolveItem(item.id, note),
        onSuccess: () => {
            message.success('Issue resolved');
            void client.invalidateQueries({ queryKey: ['recon-items'] });
        },
        onSettled: (_, err) => {
            // resolved elsewhere meanwhile: show it as it stands
            if (err instanceof ApiError && err.status === 409) void client.invalidateQueries({ queryKey: ['recon-items'] });
        },
    });
    return (
        <Modal open title="Resolve the issue" okText="Resolve" onOk={() => form.submit()} {...lockWhile(resolve.isPending, onClose)}>
            {resolve.error && <Alert type="error" showIcon message={errorText(resolve.error)} style={{ marginBottom: 12 }} />}
            <Flex vertical gap={12}>
                <Typography.Text>
                    {issues[item.issue]?.label ?? item.issue}: {item.key}
                </Typography.Text>
                <Typography.Text type="secondary">
                    Make the fix first, with the tools that make it (a correction in the member&apos;s wallet, say). Resolving records that the issue is handled; it stays resolved
                    if a later run finds it again.
                </Typography.Text>
                <Form form={form} layout="vertical" requiredMark={false} onFinish={(v) => resolve.mutate(v.note.trim(), { onSuccess: onClose })}>
                    <Form.Item name="note" label="Note" rules={[{ required: true, whitespace: true, message: 'Say what was done' }]}>
                        <Input.TextArea rows={2} maxLength={255} autoFocus />
                    </Form.Item>
                </Form>
            </Flex>
        </Modal>
    );
}

/** One run and the issues of its day and kind as they stand. */
export function ReconRunPage() {
    const { id = '' } = useParams();
    const { api } = useServices();
    const navigate = useNavigate();
    const [status, setStatus] = useState<ItemStatus | 'all'>('open');
    const [resolving, setResolving] = useState<ReconItem | null>(null);
    const run = useQuery({
        queryKey: ['recon-run', id],
        queryFn: () => api.reconRun(id),
        refetchInterval: (q) => (q.state.data?.status === 'running' ? 1000 : false),
    });
    const r = run.data;
    const items = useQuery({
        queryKey: ['recon-items', id, status, r?.status],
        queryFn: () => api.reconItems(id, status === 'all' ? undefined : status),
        enabled: !!r && r.status !== 'running',
    });

    const back = (
        <Button type="text" icon={<ArrowLeftOutlined />} onClick={() => navigate('/reconciliation')}>
            Reconciliation
        </Button>
    );
    if (run.error) {
        return (
            <Flex vertical>
                {back}
                <Result status={run.error instanceof ApiError && run.error.status === 404 ? '404' : 'error'} title={errorText(run.error)} />
            </Flex>
        );
    }
    const kind = r?.kind ?? 'provider';
    const columns = [
        {
            title: 'Issue',
            dataIndex: 'issue',
            width: 200,
            render: (i: string, it: ReconItem) => (
                <Flex vertical gap={4}>
                    <Typography.Text strong title={issues[i]?.detail}>
                        {issues[i]?.label ?? i}
                    </Typography.Text>
                    <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                        {it.key}
                    </Typography.Text>
                    <Tag color={itemStatuses[it.status]?.color} style={{ width: 'fit-content' }}>
                        {itemStatuses[it.status]?.label ?? it.status}
                    </Tag>
                </Flex>
            ),
        },
        { title: 'Ours (payment)', dataIndex: 'ours', render: (o: ReconItem['ours']) => <SideRecord kind={kind} side="ours" rec={o} /> },
        {
            title: kind === 'provider' ? 'Theirs (provider)' : 'Theirs (platform)',
            dataIndex: 'theirs',
            render: (o: ReconItem['theirs']) => <SideRecord kind={kind} side="theirs" rec={o} />,
        },
        {
            title: 'Handling',
            key: 'handling',
            width: 220,
            render: (_: unknown, it: ReconItem) =>
                it.status === 'open' ? (
                    <Button size="small" onClick={() => setResolving(it)} data-testid={`resolve-${it.id}`}>
                        Resolve
                    </Button>
                ) : it.status === 'resolved' ? (
                    <Flex vertical>
                        <Typography.Text>{it.note}</Typography.Text>
                        <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                            {it.resolved_by?.replace(/^admin:/, 'Admin #')} · {dateTime(it.resolved_at)}
                        </Typography.Text>
                    </Flex>
                ) : (
                    <Typography.Text type="secondary">Not found by a later run</Typography.Text>
                ),
        },
    ];

    return (
        <Flex vertical gap={16}>
            <Flex justify="space-between" align="center">
                {back}
                <Button icon={<ReloadOutlined />} aria-label="Reload" onClick={() => void Promise.all([run.refetch(), items.refetch()])} />
            </Flex>
            <Card loading={run.isLoading} title={r && `${kinds[r.kind]?.label ?? r.kind} reconciliation of ${r.day}`}>
                {r && (
                    <Flex vertical gap={12}>
                        <Typography.Text type="secondary">{kinds[r.kind]?.detail}</Typography.Text>
                        <Descriptions size="small" column={{ xs: 1, md: 3 }} bordered data-testid="run">
                            <Descriptions.Item label="Status">
                                <Tag color={runStatuses[r.status]?.color}>{runStatuses[r.status]?.label ?? r.status}</Tag>
                            </Descriptions.Item>
                            <Descriptions.Item label="Matched">{count(r.matched)}</Descriptions.Item>
                            <Descriptions.Item label="Issues found">{count(r.issues)}</Descriptions.Item>
                            <Descriptions.Item label="Cleared by this run">{count(r.cleared)}</Descriptions.Item>
                            <Descriptions.Item label="Started by">
                                <StartedBy by={r.started_by} />
                            </Descriptions.Item>
                            <Descriptions.Item label="Run">
                                #{r.id}, {dateTime(r.started_at)} to {dateTime(r.finished_at)}
                            </Descriptions.Item>
                        </Descriptions>
                        {r.status === 'failed' && <Alert type="error" showIcon message="The run failed and changed nothing" description={r.error} />}
                    </Flex>
                )}
            </Card>
            <Card
                size="small"
                title={`Issues of ${r?.day ?? ''}`}
                extra={
                    <Segmented
                        value={status}
                        onChange={(v) => setStatus(v as ItemStatus | 'all')}
                        options={[
                            { value: 'open', label: 'Open' },
                            { value: 'resolved', label: 'Resolved' },
                            { value: 'cleared', label: 'Cleared' },
                            { value: 'all', label: 'All' },
                        ]}
                        data-testid="item-status"
                    />
                }
            >
                <Typography.Paragraph type="secondary">
                    The issues of the day and kind as they stand now, as every run of the day left them. One a later run no longer finds is cleared.
                </Typography.Paragraph>
                {items.error && <Typography.Text type="danger">{errorText(items.error)}</Typography.Text>}
                {r?.status === 'running' ? (
                    <Empty description="The run is under way" />
                ) : (
                    <Table<ReconItem>
                        rowKey="id"
                        size="small"
                        columns={columns}
                        dataSource={items.data}
                        loading={items.isLoading}
                        scroll={{ x: 900 }}
                        pagination={{ pageSize: 50, hideOnSinglePage: true }}
                        data-testid="items-table"
                    />
                )}
            </Card>
            {resolving && <ResolveDialog item={resolving} onClose={() => setResolving(null)} />}
        </Flex>
    );
}
