import { useQuery, useQueryClient } from '@tanstack/react-query';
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

    return (
        <>
            <h2>{t('topup.choose')}</h2>
            {packs.isError && <Notice kind="error">{errorText(t, packs.error)}</Notice>}
            {room !== null && (
                <p className="hint" data-testid="room">
                    {t('topup.room', { room: room.toLocaleString('en-US') })} <Link to="/member/limits">{t('topup.limits')}</Link>
                </p>
            )}
            <ul className="packs">
                {packs.data?.map((p) => (
                    <li key={p.code} className="pack">
                        <strong>{credits(p.credits)}</strong>
                        <span className="muted">{t('topup.price', { price: p.price })}</span>
                        {room !== null && p.price > room ? (
                            <span className="tag">{t('topup.overLimit')}</span>
                        ) : (
                            <AsyncForm submit={() => buy(p.code)} label={t('topup.buy')}>
                                {null}
                            </AsyncForm>
                        )}
                    </li>
                ))}
            </ul>

            {order.data && (
                <div className="order" data-testid="order">
                    <Notice kind={status === 'credited' ? 'success' : status === 'failed' || status === 'expired' ? 'error' : 'info'}>
                        {orderText(order.data)}
                    </Notice>
                    {status === 'pending' && payUrl && (
                        <a className="button" href={payUrl} target="_blank" rel="noopener" data-testid="pay-link">
                            {t('topup.pay')}
                        </a>
                    )}
                    {status === 'credited' && <Notice kind="success">{t('topup.credited')}</Notice>}
                </div>
            )}

            <h2>{t('topup.recent')}</h2>
            <ul className="orders">
                {recent.data?.items.map((o) => (
                    <li key={o.id}>
                        {dateTime(o.created_at, lang)} · {credits(o.credits)} · {orderText(o)}
                    </li>
                ))}
            </ul>
            {recent.data?.items.length === 0 && <p className="muted">{t('table.empty')}</p>}
        </>
    );
}
