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
}
