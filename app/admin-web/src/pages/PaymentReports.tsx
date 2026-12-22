// Payments: payment's cash report by period, or by period and pack.
import { ReloadOutlined } from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import { Button, Card, Flex, Spin, Switch, Table, Typography } from 'antd';
import { lazy, Suspense, useState } from 'react';
import type { PaymentPeriod } from '../api/admin';
import { useServices } from '../context';
import { credits, errorText } from '../format';
import { locale, useI18n, type MessageKey } from '../i18n';
import { count, dayRange, defaultRange, ExportButton, PeriodCell, PeriodPicker, Tiles, type Period } from './reports';

const ReportChart = lazy(() => import('./ReportChart'));

const right = 'right' as const;

/** Simulated TWD, whole dollars. */
export const twd = (v: number) => `TWD ${v.toLocaleString(locale())}`;

export function paymentTotals(rows: PaymentPeriod[]) {
    const t = { paid_amount: 0, credited_credits: 0, created: 0, paid: 0, credited: 0, failed: 0, expired: 0 };
    for (const r of rows) {
        for (const k of Object.keys(t) as (keyof typeof t)[]) t[k] += r[k];
    }
    return t;
}

export default function PaymentReports() {
    const { api } = useServices();
    const { t } = useI18n();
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
    const sum = paymentTotals(chart);
    const table = byPack ? packs : report;
    const rows = table.data ?? [];
    const by = t(`reports.by.${period.group}` as MessageKey);

    const columns = [
        { title: t('reports.period'), dataIndex: 'period', fixed: 'left' as const, render: (p: string, r: PaymentPeriod) => <PeriodCell period={p} closed={r.closed} /> },
        ...(byPack ? [{ title: t('records.pack'), dataIndex: 'pack_code' }] : []),
        { title: t('payrep.cashIn'), dataIndex: 'paid_amount', align: right, render: (v: number) => <span className="nowrap amount">{twd(v)}</span> },
        { title: t('payrep.issued'), dataIndex: 'credited_credits', align: right, render: (v: number) => <span className="nowrap amount">{credits(v)}</span> },
        { title: t('payrep.created'), dataIndex: 'created', align: right, render: count },
        { title: t('payrep.paid'), dataIndex: 'paid', align: right, render: count },
        { title: t('order.credited'), dataIndex: 'credited', align: right, render: count },
        { title: t('order.failed'), dataIndex: 'failed', align: right, render: count },
        { title: t('order.expired'), dataIndex: 'expired', align: right, render: count },
    ];

    return (
        <Flex vertical gap={16}>
            <Flex justify="space-between" align="center" wrap gap={12}>
                <Typography.Title level={3} style={{ margin: 0 }}>
                    {t('nav.paymentReports')}
                </Typography.Title>
                <Flex gap={8} wrap align="center">
                    <PeriodPicker value={period} onChange={setPeriod} />
                    <Flex gap={6} align="center">
                        <Switch checked={byPack} onChange={setByPack} size="small" data-testid="by-pack" />
                        <Typography.Text>{t('payrep.byPack')}</Typography.Text>
                    </Flex>
                    <Button icon={<ReloadOutlined />} aria-label={t('common.reload')} onClick={() => void Promise.all([report.refetch(), byPack && packs.refetch()])} />
                </Flex>
            </Flex>
            {(report.error || table.error) && <Typography.Text type="danger">{errorText(t, report.error ?? table.error)}</Typography.Text>}
            <Tiles
                loading={report.isLoading}
                tiles={[
                    { title: t('payrep.cashIn'), value: twd(sum.paid_amount), hint: t('payrep.cashInHint') },
                    { title: t('payrep.issued'), value: credits(sum.credited_credits), hint: t('payrep.issuedHint') },
                    { title: t('payrep.ordersPaid'), value: count(sum.paid) },
                    { title: t('payrep.ordersFailed'), value: count(sum.failed) },
                    { title: t('payrep.ordersExpired'), value: count(sum.expired) },
                ]}
            />
            <Card title={t('payrep.cashInTwd')} size="small">
                <Suspense fallback={<Spin />}>
                    <ReportChart unit="TWD" periods={chart.map((r) => r.period)} series={[{ name: t('payrep.cashIn'), type: 'bar', data: chart.map((r) => r.paid_amount) }]} />
                </Suspense>
            </Card>
            <Card
                title={byPack ? t('payrep.byAndPack', { by }) : by}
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
                {t('payrep.note')}
            </Typography.Text>
        </Flex>
    );
}
