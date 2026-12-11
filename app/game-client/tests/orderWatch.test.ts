import assert from 'node:assert/strict';
import { test } from 'node:test';

import type { Order, OrderStatus } from '../assets/scripts/api/paymentApi';
import { ORDER_POLL_MS, ORDER_WATCH_MS, OrderWatch } from '../assets/scripts/member/orderWatch';

const order = (status: OrderStatus): Order => ({
    id: '42', pack_code: 'p1', amount: 30, credits: 30_000, status, provider: 'mock', created_at: '',
});

function deps(statuses: (OrderStatus | Error)[]) {
    let clock = 0;
    const waits: number[] = [];
    return {
        waits,
        d: {
            get: async () => {
                const s = statuses.shift();
                if (!s) throw new Error('no more statuses');
                if (s instanceof Error) throw s;
                return order(s);
            },
            wait: async (ms: number) => { waits.push(ms); clock += ms; },
            now: () => clock,
        },
    };
}

test('polls until the order is credited, reporting each change once', async () => {
    const { d, waits } = deps(['pending', 'paid', 'paid', 'credited']);
    const seen: OrderStatus[] = [];
    const final = await new OrderWatch(d, (o) => seen.push(o.status)).run(order('pending'));
    assert.equal(final.status, 'credited');
    assert.deepEqual(seen, ['paid', 'credited']);
    assert.ok(waits.every((w) => w === ORDER_POLL_MS));
});

test('network errors are retried', async () => {
    const { d } = deps([new Error('offline'), 'failed']);
    const final = await new OrderWatch(d, () => undefined).run(order('pending'));
    assert.equal(final.status, 'failed');
});

test('gives up after the watch time and on cancel', async () => {
    const forever = deps(Array.from({ length: ORDER_WATCH_MS / ORDER_POLL_MS + 5 }, () => 'pending' as OrderStatus));
    assert.equal((await new OrderWatch(forever.d, () => undefined).run(order('pending'))).status, 'pending');

    const c = deps(['pending', 'pending']);
    const w = new OrderWatch({ ...c.d, wait: async () => { w.cancel(); } }, () => undefined);
    assert.equal((await w.run(order('pending'))).status, 'pending');
});

test('an order that is already final is not polled', async () => {
    const { d, waits } = deps([]);
    await new OrderWatch(d, () => undefined).run(order('credited'));
    assert.equal(waits.length, 0);
});
