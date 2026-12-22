// The record queries: ledger, bets (rounds) and top-up orders. Each table
// stands alone on its page, or sits in a member's tabs with the member fixed.
import { ReloadOutlined, SearchOutlined } from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import { Button, Card, DatePicker, Descriptions, Flex, Form, Input, InputNumber, Select, Space, Spin, Table, Tag, Typography } from 'antd';
import type { Dayjs } from 'dayjs';
import { useState } from 'react';
import { Link } from 'react-router';
import type { LedgerEntry, LedgerType, OrderStatus, PaymentOrder, RecordQuery, Round } from '../api/admin';
import type { ListResult } from '../api/http';
import { useServices } from '../context';
import { credits, dateTime, errorText, signedCredits } from '../format';
import { locale, useI18n, type MessageKey } from '../i18n';

export const ledgerTypes: Record<LedgerType, { label: MessageKey; color: string }> = {
    signup_bonus: { label: 'ledger.signup_bonus', color: 'purple' },
    bet: { label: 'ledger.bet', color: 'default' },
    payout: { label: 'ledger.payout', color: 'green' },
    bet_rollback: { label: 'ledger.bet_rollback', color: 'orange' },
    deposit: { label: 'ledger.deposit', color: 'blue' },
    bonus: { label: 'common.bonus', color: 'cyan' },
    admin_adjust: { label: 'common.correction', color: 'magenta' },
};

export const orderStatuses: Record<OrderStatus, { label: MessageKey; color: string }> = {
    pending: { label: 'order.pending', color: 'default' },
    paid: { label: 'order.paid', color: 'gold' },
    credited: { label: 'order.credited', color: 'green' },
    failed: { label: 'order.failed', color: 'red' },
    expired: { label: 'order.expired', color: 'default' },
};

const nowrap = (v: string | null | undefined) => <span className="nowrap">{dateTime(v)}</span>;

function Amount({ cents }: { cents: number }) {
    return <Typography.Text type={cents > 0 ? 'success' : cents < 0 ? 'danger' : undefined} className="nowrap amount">{signedCredits(cents)}</Typography.Text>;
}

function MemberLink({ id }: { id: string }) {
    return <Link to={`/members/${id}`}>#{id}</Link>;
}

interface Filters {
    user_id?: string;
    range?: [Dayjs | null, Dayjs | null] | null;
    [k: string]: unknown;
}

/** The form values as a query: trimmed, empty ones dropped, the range in RFC 3339. */
function toQuery(v: Filters, extra: (keyof RecordQuery)[]): RecordQuery {
    const q: RecordQuery = {};
    const id = v.user_id?.trim();
    if (id) q.user_id = id;
    if (v.range?.[0]) q.from = v.range[0].startOf('day').toISOString();
    if (v.range?.[1]) q.to = v.range[1].add(1, 'day').startOf('day').toISOString();
    for (const k of extra) {
        const x = v[k];
        if (typeof x === 'string' ? x.trim() : x !== undefined && x !== null) {
            (q as Record<string, unknown>)[k] = typeof x === 'string' ? x.trim() : x;
        }
    }
    return q;
}

/** A filtered, paged list: the form's query plus the paging. */
function useRecords<T>(key: string, fixed: RecordQuery, fetch: (q: RecordQuery) => Promise<ListResult<T>>) {
    const [filters, setFilters] = useState<RecordQuery>({});
    const [page, setPage] = useState({ page: 1, size: 20 });
    const q = { ...filters, ...fixed, ...page };
    const result = useQuery({ queryKey: [key, q], queryFn: () => fetch(q) });
    return {
        result,
        search: (f: RecordQuery) => {
            setFilters(f);
            setPage({ page: 1, size: page.size });
        },
        pagination: {
            current: page.page,
            pageSize: page.size,
            total: result.data?.page.total,
            showSizeChanger: true,
            onChange: (p: number, s: number) => setPage({ page: p, size: s }),
        },
    };
}

interface FilterBarProps {
    /** Hide the member filter: the member is fixed. */
    member?: boolean;
    children?: React.ReactNode;
    onSearch: (v: Filters) => void;
    onReload: () => void;
}

function FilterBar({ member = true, children, onSearch, onReload }: FilterBarProps) {
    const { t } = useI18n();
    return (
        <Form layout="inline" onFinish={onSearch} style={{ marginBottom: 16, rowGap: 8 }}>
            {member && (
                <Form.Item name="user_id" rules={[{ pattern: /^\s*\d*\s*$/, message: t('records.digits') }]}>
                    <Input placeholder={t('records.memberId')} allowClear style={{ width: 140 }} />
                </Form.Item>
            )}
            {children}
            <Form.Item name="range">
                <DatePicker.RangePicker allowEmpty={[true, true]} />
            </Form.Item>
            <Space>
                <Button type="primary" htmlType="submit" icon={<SearchOutlined />}>
                    {t('common.search')}
                </Button>
                <Button icon={<ReloadOutlined />} onClick={onReload} aria-label={t('common.reload')} />
            </Space>
        </Form>
    );
}

export function LedgerTable({ userId }: { userId?: string }) {
    const { api } = useServices();
    const fixed = userId ? { user_id: userId } : {};
    const { t } = useI18n();
    const { result, search, pagination } = useRecords('ledger', fixed, (q) => api.ledger(q));
    const columns = [
        { title: t('common.time'), dataIndex: 'created_at', width: 190, render: nowrap },
        ...(userId ? [] : [{ title: t('common.member'), dataIndex: 'user_id', width: 100, render: (id: string) => <MemberLink id={id} /> }]),
        { title: t('records.type'), dataIndex: 'type', render: (ty: LedgerType) => <Tag color={ledgerTypes[ty]?.color}>{ledgerTypes[ty] ? t(ledgerTypes[ty].label) : ty}</Tag> },
        { title: t('records.amount'), dataIndex: 'amount', align: 'right' as const, render: (c: number) => <Amount cents={c} /> },
        { title: t('records.balanceAfter'), dataIndex: 'balance_after', align: 'right' as const, render: (c: number) => <span className="nowrap amount">{credits(c)}</span> },
        { title: t('records.reference'), key: 'ref', width: 200, ellipsis: true, render: (_: unknown, e: LedgerEntry) => `${e.ref_type} ${e.ref_id}` },
        { title: t('records.operator'), dataIndex: 'operator', render: (o: string) => o || <Typography.Text type="secondary">—</Typography.Text> },
        { title: t('records.remark'), dataIndex: 'remark', ellipsis: true },
    ];
    return (
        <>
            <FilterBar member={!userId} onSearch={(v) => search(toQuery(v, ['type']))} onReload={() => void result.refetch()}>
                <Form.Item name="type">
                    <Select allowClear placeholder={t('records.anyType')} style={{ width: 160 }} options={Object.entries(ledgerTypes).map(([value, ty]) => ({ value, label: t(ty.label) }))} />
                </Form.Item>
            </FilterBar>
            {result.error && <Typography.Text type="danger">{errorText(t, result.error)}</Typography.Text>}
            <Table<LedgerEntry> rowKey="id" size="middle" columns={columns} dataSource={result.data?.items} loading={result.isLoading} scroll={{ x: 1200 }} pagination={pagination} data-testid="ledger-table" />
        </>
    );
}

/** Indented JSON with arrays of numbers kept on one line (a reel grid). */
export function compactJson(v: unknown): string {
    return JSON.stringify(v, null, 2).replace(/\[\s*(-?[\d.]+(?:,\s*-?[\d.]+)*)\s*\]/g, (_, inner: string) => `[${inner.split(/,\s*/).join(', ')}]`);
}

/** A round's details, with the game's result, read when the row opens. */
function RoundDetail({ id }: { id: string }) {
    const { api } = useServices();
    const { t } = useI18n();
    const round = useQuery({ queryKey: ['round', id], queryFn: () => api.round(id) });
    if (round.isLoading) return <Spin size="small" />;
    if (round.error) return <Typography.Text type="danger">{errorText(t, round.error)}</Typography.Text>;
    return <pre className="json">{compactJson(round.data?.result ?? null)}</pre>;
}

export function RoundsTable({ userId }: { userId?: string }) {
    const { api } = useServices();
    const fixed = userId ? { user_id: userId } : {};
    const { t } = useI18n();
    const { result, search, pagination } = useRecords('rounds', fixed, (q) => api.rounds(q));
    const columns = [
        { title: t('common.time'), dataIndex: 'created_at', width: 190, render: nowrap },
        { title: t('records.round'), dataIndex: 'id', render: (id: string) => <Typography.Text type="secondary">#{id}</Typography.Text> },
        ...(userId ? [] : [{ title: t('common.member'), dataIndex: 'user_id', render: (id: string) => <MemberLink id={id} /> }]),
        { title: t('dashboard.game'), dataIndex: 'game_code', render: (g: string, r: Round) => <Flex gap={4}>{g}{r.is_free_spin && <Tag color="purple">{t('records.freeSpin')}</Tag>}</Flex> },
        { title: t('dashboard.bet'), dataIndex: 'bet', align: 'right' as const, render: (c: number) => <span className="nowrap amount">{credits(c)}</span> },
        {
            title: t('dashboard.win'),
            dataIndex: 'win',
            align: 'right' as const,
            render: (c: number, r: Round) => (
                <Typography.Text strong={c > 0} type={r.bet > 0 && c >= r.bet * 50 ? 'warning' : undefined} className="nowrap amount">
                    {credits(c)}
                </Typography.Text>
            ),
        },
        { title: t('records.balanceAfter'), dataIndex: 'balance_after', align: 'right' as const, render: (c: number) => <span className="nowrap amount">{credits(c)}</span> },
    ];
    return (
        <>
            <FilterBar
                member={!userId}
                onSearch={(v) => {
                    const q = toQuery(v, ['game_code']);
                    if (typeof v.min_win === 'number') q.min_win = Math.round(v.min_win * 100);
                    search(q);
                }}
                onReload={() => void result.refetch()}
            >
                <Form.Item name="game_code">
                    <Input placeholder={t('records.gameCode')} allowClear style={{ width: 140 }} />
                </Form.Item>
                <Form.Item name="min_win">
                    <InputNumber placeholder={t('records.minWin')} min={0} style={{ width: 160 }} />
                </Form.Item>
            </FilterBar>
            {result.error && <Typography.Text type="danger">{errorText(t, result.error)}</Typography.Text>}
            <Table<Round>
                rowKey="id"
                size="middle"
                columns={columns}
                dataSource={result.data?.items}
                loading={result.isLoading}
                scroll={{ x: 900 }}
                expandable={{ expandedRowRender: (r) => <RoundDetail id={r.id} /> }}
                pagination={pagination}
                data-testid="rounds-table"
            />
        </>
    );
}

function OrderDetail({ o }: { o: PaymentOrder }) {
    const { t } = useI18n();
    return (
        <Descriptions size="small" column={{ xs: 1, md: 2 }} bordered>
            <Descriptions.Item label={t('records.provider')}>{o.provider}</Descriptions.Item>
            <Descriptions.Item label={t('records.tradeNo')}>{o.provider_trade_no || '—'}</Descriptions.Item>
            <Descriptions.Item label={t('records.paid')}>{dateTime(o.paid_at)}</Descriptions.Item>
            <Descriptions.Item label={t('records.credited')}>{dateTime(o.credited_at)}</Descriptions.Item>
            <Descriptions.Item label={t('records.creditAttempts')}>{o.credit_attempts}</Descriptions.Item>
            <Descriptions.Item label={t('records.creditError')}>{o.credit_error || '—'}</Descriptions.Item>
        </Descriptions>
    );
}

export function PaymentsTable({ userId }: { userId?: string }) {
    const { api } = useServices();
    const fixed = userId ? { user_id: userId } : {};
    const { t } = useI18n();
    const { result, search, pagination } = useRecords('payments', fixed, (q) => api.payments(q));
    const columns = [
        { title: t('common.created'), dataIndex: 'created_at', width: 190, render: nowrap },
        { title: t('records.order'), dataIndex: 'id', render: (id: string) => <Typography.Text type="secondary">#{id}</Typography.Text> },
        ...(userId ? [] : [{ title: t('common.member'), dataIndex: 'user_id', render: (id: string) => <MemberLink id={id} /> }]),
        { title: t('records.pack'), dataIndex: 'pack_code' },
        { title: t('records.price'), dataIndex: 'amount', align: 'right' as const, render: (n: number) => n.toLocaleString(locale()) },
        { title: t('common.credits'), dataIndex: 'credits', align: 'right' as const, render: (c: number) => <span className="nowrap amount">{credits(c)}</span> },
        { title: t('common.status'), dataIndex: 'status', render: (s: OrderStatus) => <Tag color={orderStatuses[s]?.color}>{orderStatuses[s] ? t(orderStatuses[s].label) : s}</Tag> },
    ];
    return (
        <>
            <FilterBar member={!userId} onSearch={(v) => search(toQuery(v, ['id', 'status']))} onReload={() => void result.refetch()}>
                <Form.Item name="id" rules={[{ pattern: /^\s*\d*\s*$/, message: t('records.digits') }]}>
                    <Input placeholder={t('records.orderId')} allowClear style={{ width: 140 }} />
                </Form.Item>
                <Form.Item name="status">
                    <Select allowClear placeholder={t('members.anyStatus')} style={{ width: 160 }} options={Object.entries(orderStatuses).map(([value, s]) => ({ value, label: t(s.label) }))} />
                </Form.Item>
            </FilterBar>
            {result.error && <Typography.Text type="danger">{errorText(t, result.error)}</Typography.Text>}
            <Table<PaymentOrder>
                rowKey="id"
                size="middle"
                columns={columns}
                dataSource={result.data?.items}
                loading={result.isLoading}
                scroll={{ x: 900 }}
                expandable={{ expandedRowRender: (o) => <OrderDetail o={o} /> }}
                pagination={pagination}
                data-testid="payments-table"
            />
        </>
    );
}

export function LedgerPage() {
    const { t } = useI18n();
    return (
        <Card title={t('nav.ledger')}>
            <LedgerTable />
        </Card>
    );
}

export function BetsPage() {
    const { t } = useI18n();
    return (
        <Card title={t('nav.bets')}>
            <RoundsTable />
        </Card>
    );
}

export function PaymentsPage() {
    const { t } = useI18n();
    return (
        <Card title={t('nav.payments')}>
            <PaymentsTable />
        </Card>
    );
}
