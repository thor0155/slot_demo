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
import { locale, useI18n, type MessageKey, type Translate } from '../i18n';
import { count, DAY } from './reports';

export const kinds: Record<ReconKind, { label: MessageKey; detail: MessageKey }> = {
    provider: { label: 'recon.kind.provider', detail: 'recon.kind.provider.detail' },
    platform: { label: 'recon.kind.platform', detail: 'recon.kind.platform.detail' },
};

const runStatuses: Record<RunStatus, { label: MessageKey; color: string }> = {
    running: { label: 'recon.run.running', color: 'processing' },
    done: { label: 'recon.run.done', color: 'success' },
    failed: { label: 'recon.run.failed', color: 'error' },
};

const itemStatuses: Record<ItemStatus, { label: MessageKey; color: string }> = {
    open: { label: 'recon.item.open', color: 'red' },
    resolved: { label: 'recon.item.resolved', color: 'green' },
    cleared: { label: 'recon.item.cleared', color: 'default' },
};

/** What each issue means, in plain words: recon.issue.<issue> and its .detail. */
const issueKeys = ['not_paid_here', 'not_on_statement', 'amount_differs', 'no_deposit', 'no_credited_order', 'credits_differ', 'not_credited'];

/** An issue's label and detail; one the page does not know shows as it is. */
export function issueText(t: Translate, issue: string): { label: string; detail?: string } {
    if (!issueKeys.includes(issue)) return { label: issue };
    return { label: t(`recon.issue.${issue}` as MessageKey), detail: t(`recon.issue.${issue}.detail` as MessageKey) };
}

/** Who started a run or resolved an issue: the schedule, or an admin. */
function byText(t: Translate, by: string): string {
    return by.replace(/^admin:/, t('recon.admin'));
}

function StartedBy({ by }: { by: string }) {
    const { t } = useI18n();
    if (by === 'schedule') return <Tag>{t('recon.schedule')}</Tag>;
    return <Typography.Text>{byText(t, by)}</Typography.Text>;
}

/** Starts a run of a day and kind, then opens it. */
function StartRun() {
    const { api } = useServices();
    const navigate = useNavigate();
    const { t } = useI18n();
    const { message } = App.useApp();
    const start = useMutation({
        mutationFn: (v: { day: Dayjs; kind: ReconKind }) => api.startRecon(v.day.format(DAY), v.kind),
        onSuccess: (run) => navigate(`/reconciliation/${run.id}`),
        onError: (err) =>
            message.error(err instanceof ApiError && err.status === 409 ? t('recon.underWay') : errorText(t, err)),
    });
    return (
        <Form layout="inline" initialValues={{ day: dayjs().subtract(1, 'day'), kind: 'provider' }} onFinish={(v) => start.mutate(v)} style={{ rowGap: 8 }}>
            <Form.Item name="day" rules={[{ required: true }]}>
                <DatePicker allowClear={false} disabledDate={(d) => d.isAfter(dayjs(), 'day')} />
            </Form.Item>
            <Form.Item name="kind">
                <Select style={{ width: 140 }} options={Object.entries(kinds).map(([value, k]) => ({ value, label: t(k.label) }))} />
            </Form.Item>
            <Button type="primary" htmlType="submit" icon={<PlayCircleOutlined />} loading={start.isPending} data-testid="start-run">
                {t('recon.start')}
            </Button>
        </Form>
    );
}

export default function Reconciliation() {
    const { api } = useServices();
    const { t } = useI18n();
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
        { title: t('recon.day'), dataIndex: 'day', render: (d: string, r: ReconRun) => <Link to={`/reconciliation/${r.id}`}>{d}</Link> },
        { title: t('common.kind'), dataIndex: 'kind', render: (k: ReconKind) => (kinds[k] ? t(kinds[k].label) : k) },
        { title: t('common.status'), dataIndex: 'status', render: (s: RunStatus) => <Tag color={runStatuses[s]?.color}>{runStatuses[s] ? t(runStatuses[s].label) : s}</Tag> },
        { title: t('recon.matched'), dataIndex: 'matched', align: 'right' as const, render: count },
        {
            title: t('recon.issues'),
            dataIndex: 'issues',
            align: 'right' as const,
            render: (n: number) => (n > 0 ? <Typography.Text type="danger" strong>{count(n)}</Typography.Text> : count(n)),
        },
        { title: t('recon.item.cleared'), dataIndex: 'cleared', align: 'right' as const, render: count },
        { title: t('recon.startedBy'), dataIndex: 'started_by', render: (b: string) => <StartedBy by={b} /> },
        { title: t('recon.started'), dataIndex: 'started_at', render: (v: string) => <span className="nowrap">{dateTime(v)}</span> },
        { title: t('recon.run'), dataIndex: 'id', render: (id: string) => <Link to={`/reconciliation/${id}`}>#{id}</Link> },
    ];

    return (
        <Flex vertical gap={16}>
            <Typography.Title level={3} style={{ margin: 0 }}>
                {t('nav.reconciliation')}
            </Typography.Title>
            <Card size="small" title={t('recon.start')}>
                <Flex vertical gap={8}>
                    <StartRun />
                    <Typography.Text type="secondary">
                        {t('recon.startHint')}
                    </Typography.Text>
                </Flex>
            </Card>
            <Card
                size="small"
                title={t('recon.runs')}
                extra={
                    <Flex gap={8} wrap>
                        <Select
                            allowClear
                            placeholder={t('recon.anyKind')}
                            style={{ width: 140 }}
                            value={kind}
                            onChange={(k) => {
                                setKind(k);
                                setPage({ ...page, page: 1 });
                            }}
                            options={Object.entries(kinds).map(([value, k]) => ({ value, label: t(k.label) }))}
                        />
                        <DatePicker.RangePicker
                            value={range}
                            onChange={(r) => {
                                setRange(r?.[0] && r[1] ? [r[0], r[1]] : null);
                                setPage({ ...page, page: 1 });
                            }}
                        />
                        <Button icon={<ReloadOutlined />} aria-label={t('common.reload')} onClick={() => void runs.refetch()} />
                    </Flex>
                }
            >
                {runs.error && <Typography.Text type="danger">{errorText(t, runs.error)}</Typography.Text>}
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
function field(t: Translate, kind: ReconKind, side: 'ours' | 'theirs', key: string, v: unknown): React.ReactNode {
    if (v === null || v === undefined || v === '') return '—';
    if (typeof v === 'number') {
        if (key === 'credits' || (kind === 'platform' && side === 'theirs' && key === 'amount')) return t('common.creditsN', { n: credits(v) });
        if (key === 'amount') return `TWD ${v.toLocaleString(locale())}`;
        return String(v);
    }
    if (typeof v === 'string' && key.endsWith('_at')) return dateTime(v);
    if (key === 'user_id') return <Link to={`/members/${String(v)}`}>#{String(v)}</Link>;
    return String(v);
}

const fieldLabels: Record<string, MessageKey> = {
    order_id: 'records.order',
    user_id: 'common.member',
    trade_no: 'recon.field.trade',
    ledger_id: 'recon.field.ledger',
    charged_at: 'recon.field.charged',
    paid_at: 'records.paid',
    credited_at: 'records.credited',
    created_at: 'common.created',
    amount: 'records.amount',
    credits: 'common.credits',
    status: 'common.status',
};

/** A field name as a label: trade_no → "Trade no". */
const label = (k: string) => k.charAt(0).toUpperCase() + k.slice(1).replace(/_/g, ' ');

/** One side's record of an issue; none when the side has no such record. */
function SideRecord({ kind, side, rec }: { kind: ReconKind; side: 'ours' | 'theirs'; rec: Record<string, unknown> | null }) {
    const { t } = useI18n();
    if (!rec) return <Typography.Text type="secondary">{t('recon.noRecord')}</Typography.Text>;
    return (
        <Descriptions size="small" column={1} colon={false} className="record">
            {Object.entries(rec).map(([k, v]) => (
                <Descriptions.Item key={k} label={fieldLabels[k] ? t(fieldLabels[k]) : label(k)}>
                    {field(t, kind, side, k, v)}
                </Descriptions.Item>
            ))}
        </Descriptions>
    );
}

/** Resolves an open issue with a note, which goes to payment and the audit log. */
function ResolveDialog({ item, onClose }: { item: ReconItem; onClose: () => void }) {
    const { api } = useServices();
    const { message } = App.useApp();
    const { t } = useI18n();
    const client = useQueryClient();
    const [form] = Form.useForm<{ note: string }>();
    const resolve = useMutation({
        mutationFn: (note: string) => api.resolveItem(item.id, note),
        onSuccess: () => {
            message.success(t('recon.resolved'));
            void client.invalidateQueries({ queryKey: ['recon-items'] });
        },
        onSettled: (_, err) => {
            // resolved elsewhere meanwhile: show it as it stands
            if (err instanceof ApiError && err.status === 409) void client.invalidateQueries({ queryKey: ['recon-items'] });
        },
    });
    return (
        <Modal open title={t('recon.resolveTitle')} okText={t('recon.resolve')} onOk={() => form.submit()} {...lockWhile(resolve.isPending, onClose)}>
            {resolve.error && <Alert type="error" showIcon title={errorText(t, resolve.error)} style={{ marginBottom: 12 }} />}
            <Flex vertical gap={12}>
                <Typography.Text>
                    {issueText(t, item.issue).label}: {item.key}
                </Typography.Text>
                <Typography.Text type="secondary">
                    {t('recon.resolveHint')}
                </Typography.Text>
                <Form form={form} layout="vertical" requiredMark={false} onFinish={(v) => resolve.mutate(v.note.trim(), { onSuccess: onClose })}>
                    <Form.Item name="note" label={t('recon.note')} rules={[{ required: true, whitespace: true, message: t('recon.noteRequired') }]}>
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
    const { t } = useI18n();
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
            {t('nav.reconciliation')}
        </Button>
    );
    if (run.error) {
        return (
            <Flex vertical>
                {back}
                <Result status={run.error instanceof ApiError && run.error.status === 404 ? '404' : 'error'} title={errorText(t, run.error)} />
            </Flex>
        );
    }
    const kind = r?.kind ?? 'provider';
    const columns = [
        {
            title: t('recon.issue'),
            dataIndex: 'issue',
            width: 200,
            render: (i: string, it: ReconItem) => (
                <Flex vertical gap={4}>
                    <Typography.Text strong title={issueText(t, i).detail}>
                        {issueText(t, i).label}
                    </Typography.Text>
                    <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                        {it.key}
                    </Typography.Text>
                    <Tag color={itemStatuses[it.status]?.color} style={{ width: 'fit-content' }}>
                        {itemStatuses[it.status] ? t(itemStatuses[it.status].label) : it.status}
                    </Tag>
                </Flex>
            ),
        },
        { title: t('recon.ours'), dataIndex: 'ours', render: (o: ReconItem['ours']) => <SideRecord kind={kind} side="ours" rec={o} /> },
        {
            title: kind === 'provider' ? t('recon.theirsProvider') : t('recon.theirsPlatform'),
            dataIndex: 'theirs',
            render: (o: ReconItem['theirs']) => <SideRecord kind={kind} side="theirs" rec={o} />,
        },
        {
            title: t('recon.handling'),
            key: 'handling',
            width: 220,
            render: (_: unknown, it: ReconItem) =>
                it.status === 'open' ? (
                    <Button size="small" onClick={() => setResolving(it)} data-testid={`resolve-${it.id}`}>
                        {t('recon.resolve')}
                    </Button>
                ) : it.status === 'resolved' ? (
                    <Flex vertical>
                        <Typography.Text>{it.note}</Typography.Text>
                        <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                            {it.resolved_by && byText(t, it.resolved_by)} · {dateTime(it.resolved_at)}
                        </Typography.Text>
                    </Flex>
                ) : (
                    <Typography.Text type="secondary">{t('recon.notFoundLater')}</Typography.Text>
                ),
        },
    ];

    return (
        <Flex vertical gap={16}>
            <Flex justify="space-between" align="center">
                {back}
                <Button icon={<ReloadOutlined />} aria-label={t('common.reload')} onClick={() => void Promise.all([run.refetch(), items.refetch()])} />
            </Flex>
            <Card loading={run.isLoading} title={r && t('recon.runTitle', { kind: kinds[r.kind] ? t(kinds[r.kind].label) : r.kind, day: r.day })}>
                {r && (
                    <Flex vertical gap={12}>
                        <Typography.Text type="secondary">{kinds[r.kind] && t(kinds[r.kind].detail)}</Typography.Text>
                        <Descriptions size="small" column={{ xs: 1, md: 3 }} bordered data-testid="run">
                            <Descriptions.Item label={t('common.status')}>
                                <Tag color={runStatuses[r.status]?.color}>{runStatuses[r.status] ? t(runStatuses[r.status].label) : r.status}</Tag>
                            </Descriptions.Item>
                            <Descriptions.Item label={t('recon.matched')}>{count(r.matched)}</Descriptions.Item>
                            <Descriptions.Item label={t('recon.issuesFound')}>{count(r.issues)}</Descriptions.Item>
                            <Descriptions.Item label={t('recon.clearedByRun')}>{count(r.cleared)}</Descriptions.Item>
                            <Descriptions.Item label={t('recon.startedBy')}>
                                <StartedBy by={r.started_by} />
                            </Descriptions.Item>
                            <Descriptions.Item label={t('recon.run')}>
                                {t('recon.runSpan', { id: r.id, from: dateTime(r.started_at), to: dateTime(r.finished_at) })}
                            </Descriptions.Item>
                        </Descriptions>
                        {r.status === 'failed' && <Alert type="error" showIcon title={t('recon.runFailed')} description={r.error} />}
                    </Flex>
                )}
            </Card>
            <Card
                size="small"
                title={t('recon.issuesOf', { day: r?.day ?? '' })}
                extra={
                    <Segmented
                        value={status}
                        onChange={(v) => setStatus(v as ItemStatus | 'all')}
                        options={[
                            { value: 'open', label: t('recon.item.open') },
                            { value: 'resolved', label: t('recon.item.resolved') },
                            { value: 'cleared', label: t('recon.item.cleared') },
                            { value: 'all', label: t('common.all') },
                        ]}
                        data-testid="item-status"
                    />
                }
            >
                <Typography.Paragraph type="secondary">
                    {t('recon.itemsHint')}
                </Typography.Paragraph>
                {items.error && <Typography.Text type="danger">{errorText(t, items.error)}</Typography.Text>}
                {r?.status === 'running' ? (
                    <Empty description={t('recon.runUnderWay')} />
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
