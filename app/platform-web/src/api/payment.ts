// payment service, /api/payment/v1 (docs/03-payment.md). Amounts: price and
// amount in (simulated) TWD, credits in cents like every balance.
import type { HttpClient, ListResult } from './http';
import type { PageQuery } from './platform';

export interface Pack {
    code: string;
    price: number;
    credits: number;
}

export type OrderStatus = 'pending' | 'paid' | 'credited' | 'failed' | 'expired';

export interface Order {
    id: string;
    pack_code: string;
    amount: number;
    credits: number;
    status: OrderStatus;
    provider: string;
    /** Only in the answer to createOrder. */
    pay_url?: string;
    paid_at?: string;
    credited_at?: string;
    created_at: string;
}

export type LimitPeriod = 'daily' | 'weekly' | 'monthly';

/** One deposit limit over a rolling window (24 hours, 7 days, 30 days), in TWD. */
export interface DepositLimit {
    period: LimitPeriod;
    platform_limit: number;
    /** The player's own; null: none, so the platform's applies. */
    own_limit: number | null;
    /** The one that applies. */
    limit: number;
    /** Pending, paid and credited orders of the window. */
    used: number;
    remaining: number;
    /** A looser limit of the player's, waiting to apply. */
    pending: { own_limit: number | null; effective_at: string } | null;
}

export interface DepositLimits {
    limits: DepositLimit[];
    /** How long a looser limit waits, in seconds. */
    increase_delay: number;
}

/** Own limits to change; null is none. A period left out keeps its limit and its pending raise. */
export type OwnLimits = Partial<Record<LimitPeriod, number | null>>;

export class PaymentApi {
    constructor(private readonly http: HttpClient) {}

    packs(): Promise<Pack[]> {
        return this.http.get('/packs');
    }

    createOrder(pack: string): Promise<Order> {
        return this.http.post('/orders', { pack });
    }

    order(id: string): Promise<Order> {
        return this.http.get(`/orders/${encodeURIComponent(id)}`);
    }

    orders(q: PageQuery): Promise<ListResult<Order>> {
        return this.http.list('/orders', { ...q });
    }

    limits(): Promise<DepositLimits> {
        return this.http.get('/limits');
    }

    /** Stricter limits apply at once; looser ones (or none) wait increase_delay. */
    setLimits(limits: OwnLimits): Promise<DepositLimits> {
        return this.http.patch('/limits', limits);
    }
}
