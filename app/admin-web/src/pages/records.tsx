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

export const ledgerTypes: Record<LedgerType, { label: string; color: string }> = {
    signup_bonus: { label: 'Signup bonus', color: 'purple' },
    bet: { label: 'Bet', color: 'default' },
    payout: { label: 'Payout', color: 'green' },
    bet_rollback: { label: 'Bet refund', color: 'orange' },
    deposit: { label: 'Top-up', color: 'blue' },
    bonus: { label: 'Bonus', color: 'cyan' },
    admin_adjust: { label: 'Correction', color: 'magenta' },
};

export const orderStatuses: Record<OrderStatus, { label: string; color: string }> = {
    pending: { label: 'Pending', color: 'default' },
    paid: { label: 'Paid, crediting', color: 'gold' },
    credited: { label: 'Credited', color: 'green' },
    failed: { label: 'Failed', color: 'red' },
    expired: { label: 'Expired', color: 'default' },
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
    return (
        <Form layout="inline" onFinish={onSearch} style={{ marginBottom: 16, rowGap: 8 }}>
            {member && (
                <Form.Item name="user_id" rules={[{ pattern: /^\s*\d*\s*$/, message: 'Digits only' }]}>
                    <Input placeholder="Member id" allowClear style={{ width: 140 }} />
                </Form.Item>
            )}
            {children}
            <Form.Item name="range">
                <DatePicker.RangePicker allowEmpty={[true, true]} />
            </Form.Item>
            <Space>
                <Button type="primary" htmlType="submit" icon={<SearchOutlined />}>
                    Search
                </Button>
                <Button icon={<ReloadOutlined />} onClick={onReload} aria-label="Reload" />
            </Space>
        </Form>
    );
}

export function LedgerTable({ userId }: { userId?: string }) {
    const { api } = useServices();
    const fixed = userId ? { user_id: userId } : {};
    const { result, search, pagination } = useRecords('ledger', fixed, (q) => api.ledger(q));
    const columns = [
        { title: 'Time', dataIndex: 'created_at', width: 190, render: nowrap },
        ...(userId ? [] : [{ title: 'Member', dataIndex: 'user_id', width: 100, render: (id: string) => <MemberLink id={id} /> }]),
        { title: 'Type', dataIndex: 'type', render: (t: LedgerType) => <Tag color={ledgerTypes[t]?.color}>{ledgerTypes[t]?.label ?? t}</Tag> },
        { title: 'Amount', dataIndex: 'amount', align: 'right' as const, render: (c: number) => <Amount cents={c} /> },
        { title: 'Balance after', dataIndex: 'balance_after', align: 'right' as const, render: (c: number) => <span className="nowrap amount">{credits(c)}</span> },
        { title: 'Reference', key: 'ref', width: 200, ellipsis: true, render: (_: unknown, e: LedgerEntry) => `${e.ref_type} ${e.ref_id}` },
        { title: 'Operator', dataIndex: 'operator', render: (o: string) => o || <Typography.Text type="secondary">—</Typography.Text> },
        { title: 'Remark', dataIndex: 'remark', ellipsis: true },
    ];
    return (
        <>
            <FilterBar member={!userId} onSearch={(v) => search(toQuery(v, ['type']))} onReload={() => void result.refetch()}>
                <Form.Item name="type">
                    <Select allowClear placeholder="Any type" style={{ width: 160 }} options={Object.entries(ledgerTypes).map(([value, t]) => ({ value, label: t.label }))} />
                </Form.Item>
            </FilterBar>
            {result.error && <Typography.Text type="danger">{errorText(result.error)}</Typography.Text>}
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
    const round = useQuery({ queryKey: ['round', id], queryFn: () => api.round(id) });
    if (round.isLoading) return <Spin size="small" />;
    if (round.error) return <Typography.Text type="danger">{errorText(round.error)}</Typography.Text>;
    return <pre className="json">{compactJson(round.data?.result ?? null)}</pre>;
}

export function RoundsTable({ userId }: { userId?: string }) {
    const { api } = useServices();
    const fixed = userId ? { user_id: userId } : {};
    const { result, search, pagination } = useRecords('rounds', fixed, (q) => api.rounds(q));
    const columns = [
        { title: 'Time', dataIndex: 'created_at', width: 190, render: nowrap },
        { title: 'Round', dataIndex: 'id', render: (id: string) => <Typography.Text type="secondary">#{id}</Typography.Text> },
        ...(userId ? [] : [{ title: 'Member', dataIndex: 'user_id', render: (id: string) => <MemberLink id={id} /> }]),
        { title: 'Game', dataIndex: 'game_code', render: (g: string, r: Round) => <Flex gap={4}>{g}{r.is_free_spin && <Tag color="purple">Free spin</Tag>}</Flex> },
        { title: 'Bet', dataIndex: 'bet', align: 'right' as const, render: (c: number) => <span className="nowrap amount">{credits(c)}</span> },
        {
            title: 'Win',
            dataIndex: 'win',
            align: 'right' as const,
            render: (c: number, r: Round) => (
                <Typography.Text strong={c > 0} type={r.bet > 0 && c >= r.bet * 50 ? 'warning' : undefined} className="nowrap amount">
                    {credits(c)}
                </Typography.Text>
            ),
        },
        { title: 'Balance after', dataIndex: 'balance_after', align: 'right' as const, render: (c: number) => <span className="nowrap amount">{credits(c)}</span> },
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
                    <Input placeholder="Game code" allowClear style={{ width: 140 }} />
                </Form.Item>
                <Form.Item name="min_win">
                    <InputNumber placeholder="Min win (credits)" min={0} style={{ width: 160 }} />
                </Form.Item>
            </FilterBar>
            {result.error && <Typography.Text type="danger">{errorText(result.error)}</Typography.Text>}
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
    return (
        <Descriptions size="small" column={{ xs: 1, md: 2 }} bordered>
            <Descriptions.Item label="Provider">{o.provider}</Descriptions.Item>
            <Descriptions.Item label="Provider trade no.">{o.provider_trade_no || '—'}</Descriptions.Item>
            <Descriptions.Item label="Paid">{dateTime(o.paid_at)}</Descriptions.Item>
            <Descriptions.Item label="Credited">{dateTime(o.credited_at)}</Descriptions.Item>
            <Descriptions.Item label="Credit attempts">{o.credit_attempts}</Descriptions.Item>
            <Descriptions.Item label="Last credit error">{o.credit_error || '—'}</Descriptions.Item>
        </Descriptions>
    );
}

export function PaymentsTable({ userId }: { userId?: string }) {
    const { api } = useServices();
    const fixed = userId ? { user_id: userId } : {};
    const { result, search, pagination } = useRecords('payments', fixed, (q) => api.payments(q));
    const columns = [
        { title: 'Created', dataIndex: 'created_at', width: 190, render: nowrap },
        { title: 'Order', dataIndex: 'id', render: (id: string) => <Typography.Text type="secondary">#{id}</Typography.Text> },
        ...(userId ? [] : [{ title: 'Member', dataIndex: 'user_id', render: (id: string) => <MemberLink id={id} /> }]),
        { title: 'Pack', dataIndex: 'pack_code' },
        { title: 'Price (TWD)', dataIndex: 'amount', align: 'right' as const, render: (n: number) => n.toLocaleString('en-US') },
        { title: 'Credits', dataIndex: 'credits', align: 'right' as const, render: (c: number) => <span className="nowrap amount">{credits(c)}</span> },
        { title: 'Status', dataIndex: 'status', render: (s: OrderStatus) => <Tag color={orderStatuses[s]?.color}>{orderStatuses[s]?.label ?? s}</Tag> },
    ];
    return (
        <>
            <FilterBar member={!userId} onSearch={(v) => search(toQuery(v, ['id', 'status']))} onReload={() => void result.refetch()}>
                <Form.Item name="id" rules={[{ pattern: /^\s*\d*\s*$/, message: 'Digits only' }]}>
                    <Input placeholder="Order id" allowClear style={{ width: 140 }} />
                </Form.Item>
                <Form.Item name="status">
                    <Select allowClear placeholder="Any status" style={{ width: 160 }} options={Object.entries(orderStatuses).map(([value, s]) => ({ value, label: s.label }))} />
                </Form.Item>
            </FilterBar>
            {result.error && <Typography.Text type="danger">{errorText(result.error)}</Typography.Text>}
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
    return (
        <Card title="Ledger">
            <LedgerTable />
        </Card>
    );
}

export function BetsPage() {
    return (
        <Card title="Bets">
            <RoundsTable />
        </Card>
    );
}

export function PaymentsPage() {
    return (
        <Card title="Top-up orders">
            <PaymentsTable />
        </Card>
    );
}
