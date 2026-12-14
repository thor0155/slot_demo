import { CheckCircleFilled, CreditCardOutlined, LoadingOutlined, ThunderboltFilled } from '@ant-design/icons';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Alert, Button, Card, Flex, Table, Tag, Typography } from 'antd';
import { useEffect, useState } from 'react';
import { Link } from 'react-router';
import type { Order } from '../../api/payment';
import { AsyncForm, Notice } from '../../components';
import { useApp } from '../../context';
import { credits, dateTime } from '../../format';
import { errorText, useI18n, type MessageKey } from '../../i18n';

const finished = new Set(['credited', 'failed', 'expired']);

/**
 * Packs from payment, with the room the player's deposit limits leave (a
 * pack above it cannot be bought). Buy creates an order; its payment page opens from a
 * click (browsers block windows opened later). The order is then polled
 * until it is credited, failed or expired. The client never marks an order
 * paid: only the provider's callback to payment does.
 */
export default function TopUp() {
    const { t, lang } = useI18n();
    const { api } = useApp();
    const queries = useQueryClient();
    const packs = useQuery({ queryKey: ['packs'], queryFn: () => api.payment.packs(), staleTime: 60_000 });
    const recent = useQuery({ queryKey: ['orders'], queryFn: () => api.payment.orders({ page: 1, size: 5 }) });
    const limits = useQuery({ queryKey: ['limits'], queryFn: () => api.payment.limits() });
    // the most the player may still top up: the tightest of their limits
    const room = limits.data ? Math.min(...limits.data.limits.map((l) => l.remaining)) : null;
    const [orderId, setOrderId] = useState<string | null>(null);
    const [payUrl, setPayUrl] = useState('');
    const order = useQuery({
        queryKey: ['order', orderId],
        queryFn: () => api.payment.order(orderId!),
        enabled: orderId !== null,
        refetchInterval: (q) => (q.state.data && finished.has(q.state.data.status) ? false : 2_000),
    });
    const status = order.data?.status;

    useEffect(() => {
        if (status === 'credited') {
            for (const key of ['wallet', 'lobby', 'ledger', 'orders', 'limits']) void queries.invalidateQueries({ queryKey: [key] });
        } else if (status) {
            for (const key of ['orders', 'limits']) void queries.invalidateQueries({ queryKey: [key] });
        }
    }, [status, queries]);

    async function buy(pack: string) {
        const o = await api.payment.createOrder(pack);
        setPayUrl(o.pay_url ?? '');
        setOrderId(o.id);
        queries.setQueryData(['order', o.id], o);
        void queries.invalidateQueries({ queryKey: ['limits'] });
    }

    const orderText = (o: Order) => t('topup.order', { id: o.id, status: t(`order.status.${o.status}` as MessageKey) });
    const statusText = (s: Order['status']) => t(`order.status.${s}` as MessageKey);

    return (
        <Flex vertical gap={20}>
            <div>
                <Typography.Title level={4}>{t('topup.choose')}</Typography.Title>
                {packs.isError && <Notice kind="error">{errorText(t, packs.error)}</Notice>}
                {room !== null && (
                    <Typography.Paragraph type="secondary" data-testid="room">
                        {t('topup.room', { room: room.toLocaleString('en-US') })} <Link to="/member/limits">{t('topup.limits')}</Link>
                    </Typography.Paragraph>
                )}
                <ul className="packs">
                    {packs.data?.map((p) => (
                        <li key={p.code}>
                            <Card className="pack" hoverable={room === null || p.price <= room}>
                                <ThunderboltFilled aria-hidden style={{ fontSize: 28, color: '#6d4aff' }} />
                                <span className="pack-credits">{credits(p.credits)}</span>
                                <Typography.Text type="secondary">{t('topup.price', { price: p.price })}</Typography.Text>
                                {room !== null && p.price > room ? (
                                    <Tag color="warning">{t('topup.overLimit')}</Tag>
                                ) : (
                                    <AsyncForm submit={() => buy(p.code)} label={t('topup.buy')}>
                                        {null}
                                    </AsyncForm>
                                )}
                            </Card>
                        </li>
                    ))}
                </ul>
            </div>

            {order.data && (
                <Card type="inner" title={t('topup.status')} data-testid="order">
                    <Flex vertical gap={12} align="flex-start">
                        <Alert
                            showIcon
                            type={status === 'credited' ? 'success' : status === 'failed' || status === 'expired' ? 'error' : 'info'}
                            icon={status === 'pending' || status === 'paid' ? <LoadingOutlined /> : undefined}
                            title={orderText(order.data)}
                            role="status"
                        />
                        {status === 'pending' && payUrl && (
                            <Button type="primary" icon={<CreditCardOutlined aria-hidden />} href={payUrl} target="_blank" rel="noopener" data-testid="pay-link">
                                {t('topup.pay')}
                            </Button>
                        )}
                        {status === 'credited' && (
                            <Typography.Text type="success">
                                <CheckCircleFilled aria-hidden /> {t('topup.credited')}
                            </Typography.Text>
                        )}
                    </Flex>
                </Card>
            )}

            <div>
                <Typography.Title level={4}>{t('topup.recent')}</Typography.Title>
                <Table<Order>
                    rowKey="id"
                    size="middle"
                    pagination={false}
                    loading={recent.isLoading}
                    dataSource={recent.data?.items}
                    locale={{ emptyText: t('table.empty') }}
                    scroll={{ x: 520 }}
                    columns={[
                        { title: t('table.time'), dataIndex: 'created_at', render: (v: string) => <span className="nowrap">{dateTime(v, lang)}</span> },
                        { title: t('table.order'), dataIndex: 'id', render: (v: string) => <span className="mono">#{v}</span> },
                        { title: t('table.credits'), dataIndex: 'credits', align: 'right' as const, render: (v: number) => <span className="num">{credits(v)}</span> },
                        {
                            title: t('table.status'),
                            dataIndex: 'status',
                            render: (s: Order['status']) => (
                                <Tag color={s === 'credited' ? 'green' : s === 'failed' || s === 'expired' ? 'red' : s === 'paid' ? 'gold' : 'default'}>{statusText(s)}</Tag>
                            ),
                        },
                    ]}
                />
            </div>
        </Flex>
    );
}
