// Follows a top-up order after the player was sent to the payment page.
// Pure (no engine imports). The order only turns paid through the provider's
// callback on the server; the client just asks until it settles.
import type { Order, OrderStatus } from '../api/paymentApi';

export const ORDER_POLL_MS = 2000;
/** Stop asking after this long; the order stays visible in the history. */
export const ORDER_WATCH_MS = 10 * 60 * 1000;

const FINAL: OrderStatus[] = ['credited', 'failed', 'expired'];

export const isFinalOrder = (o: Order) => FINAL.includes(o.status);

export interface WatchDeps {
    get(id: string): Promise<Order>;
    wait(ms: number): Promise<void>;
    now(): number;
}

/**
 * Polls the order until it is final, the watch times out, or cancel() is
 * called. onUpdate gets every status change. Network errors are retried.
 */
export class OrderWatch {
    private cancelled = false;

    constructor(private readonly d: WatchDeps, private readonly onUpdate: (o: Order) => void) {}

    cancel(): void {
        this.cancelled = true;
    }

    async run(order: Order): Promise<Order> {
        let last = order;
        const deadline = this.d.now() + ORDER_WATCH_MS;
        while (!this.cancelled && !isFinalOrder(last) && this.d.now() < deadline) {
            await this.d.wait(ORDER_POLL_MS);
            if (this.cancelled) break;
            let next: Order;
            try {
                next = await this.d.get(order.id);
            } catch {
                continue; // offline for a moment: ask again next round
            }
            if (next.status !== last.status) this.onUpdate(next);
            last = next;
        }
        return last;
    }
}
