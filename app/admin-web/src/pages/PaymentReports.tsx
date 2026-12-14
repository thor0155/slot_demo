// Payments: payment's cash report by period, or by period and pack.
import { ReloadOutlined } from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import { Button, Card, Flex, Spin, Switch, Table, Typography } from 'antd';
import { lazy, Suspense, useState } from 'react';
import type { PaymentPeriod } from '../api/admin';
import { useServices } from '../context';
import { credits, errorText } from '../format';
import { count, dayRange, defaultRange, ExportButton, PeriodCell, PeriodPicker, Tiles, type Period } from './reports';

const ReportChart = lazy(() => import('./ReportChart'));

const right = 'right' as const;

/** Simulated TWD, whole dollars. */
export const twd = (v: number) => `TWD ${v.toLocaleString('en-US')}`;

export function paymentTotals(rows: PaymentPeriod[]) {
    const t = { paid_amount: 0, credited_credits: 0, created: 0, paid: 0, credited: 0, failed: 0, expired: 0 };
    for (const r of rows) {
        for (const k of Object.keys(t) as (keyof typeof t)[]) t[k] += r[k];
    }
    return t;
}

export default function PaymentReports() {
    const { api } = useServices();
    const [period, setPeriod] = useState<Period>({ group: 'day', range: defaultRange('day') });
    const [byPack, setByPack] = useState(false);
    const range = dayRange(period.group, period.range);
    // the tiles and the chart: every period listed, with or without sales
    const report = useQuery({
        queryKey: ['payment-report', range, period.group, false],
        queryFn: () => api.paymentReport(range, period.group, false),
    });
    // the table by pack: only the periods and packs sold
    const packs = useQuery({
        queryKey: ['payment-report', range, period.group, true],
        queryFn: () => api.paymentReport(range, period.group, true),
        enabled: byPack,
    });
    const chart = report.data ?? [];
    const t = paymentTotals(chart);
    const table = byPack ? packs : report;
    const rows = table.data ?? [];
    const unit = { day: 'day', month: 'month', year: 'year' }[period.group];

    const columns = [
        { title: 'Period', dataIndex: 'period', fixed: 'left' as const, render: (p: string, r: PaymentPeriod) => <PeriodCell period={p} closed={r.closed} /> },
        ...(byPack ? [{ title: 'Pack', dataIndex: 'pack_code' }] : []),
        { title: 'Cash-in', dataIndex: 'paid_amount', align: right, render: (v: number) => <span className="nowrap amount">{twd(v)}</span> },
        { title: 'Credits issued', dataIndex: 'credited_credits', align: right, render: (v: number) => <span className="nowrap amount">{credits(v)}</span> },
        { title: 'Created', dataIndex: 'created', align: right, render: count },
        { title: 'Paid', dataIndex: 'paid', align: right, render: count },
        { title: 'Credited', dataIndex: 'credited', align: right, render: count },
        { title: 'Failed', dataIndex: 'failed', align: right, render: count },
        { title: 'Expired', dataIndex: 'expired', align: right, render: count },
    ];

    return (
        <Flex vertical gap={16}>
            <Flex justify="space-between" align="center" wrap gap={12}>
                <Typography.Title level={3} style={{ margin: 0 }}>
                    Payments
                </Typography.Title>
                <Flex gap={8} wrap align="center">
                    <PeriodPicker value={period} onChange={setPeriod} />
                    <Flex gap={6} align="center">
                        <Switch checked={byPack} onChange={setByPack} size="small" data-testid="by-pack" />
                        <Typography.Text>By pack</Typography.Text>
                    </Flex>
                    <Button icon={<ReloadOutlined />} aria-label="Reload" onClick={() => void Promise.all([report.refetch(), byPack && packs.refetch()])} />
                </Flex>
            </Flex>
            {(report.error || table.error) && <Typography.Text type="danger">{errorText(report.error ?? table.error)}</Typography.Text>}
            <Tiles
                loading={report.isLoading}
                tiles={[
                    { title: 'Cash-in', value: twd(t.paid_amount), hint: 'Orders paid, by the day they were paid' },
                    { title: 'Credits issued', value: credits(t.credited_credits), hint: 'Credits of the orders credited, by the day they were credited' },
                    { title: 'Orders paid', value: count(t.paid) },
                    { title: 'Orders failed', value: count(t.failed) },
                    { title: 'Orders expired', value: count(t.expired) },
                ]}
            />
            <Card title="Cash-in (TWD)" size="small">
                <Suspense fallback={<Spin />}>
                    <ReportChart unit="TWD" periods={chart.map((r) => r.period)} series={[{ name: 'Cash-in', type: 'bar', data: chart.map((r) => r.paid_amount) }]} />
                </Suspense>
            </Card>
            <Card
                title={byPack ? `By ${unit} and pack` : `By ${unit}`}
                size="small"
                extra={<ExportButton report="payments" query={{ ...range, group: period.group, by: byPack ? 'pack' : undefined }} disabled={!rows.length} />}
            >
                <Table<PaymentPeriod>
                    rowKey={(r) => `${r.period}:${r.pack_code ?? ''}`}
                    size="small"
                    columns={columns}
                    dataSource={[...rows].reverse()}
                    loading={table.isLoading}
                    scroll={{ x: 1000 }}
                    pagination={{ pageSize: 31, hideOnSinglePage: true }}
                    data-testid="payments-report-table"
                />
            </Card>
            <Typography.Text type="secondary">
                Top-ups are simulated: the only provider is the mock one. Orders are counted by the day they were created; failed and expired ones too. Paid and credited orders count on
                the day they were paid or credited.
            </Typography.Text>
        </Flex>
    );
}
