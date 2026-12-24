import assert from 'node:assert/strict';
import { test } from 'node:test';

import { credits, dateTime, pageCount, newReqId } from '../assets/scripts/core/format';
import { Store } from '../assets/scripts/core/Store';

test('credits formats cents', () => {
    assert.equal(credits(0), '0.00');
    assert.equal(credits(5), '0.05');
    assert.equal(credits(100), '1.00');
    assert.equal(credits(1_000_000), '10,000.00');
    assert.equal(credits(123_456_789), '1,234,567.89');
    assert.equal(credits(-250), '-2.50');
});

test('req ids satisfy the protocol', () => {
    const a = newReqId();
    assert.match(a, /^[A-Za-z0-9_-]{8,40}$/);
    assert.notEqual(a, newReqId());
});

test('store notifies subscribers until they leave', () => {
    const s = new Store();
    const seen: number[] = [];
    const off = s.subscribe((st) => seen.push(st.balance));
    s.set({ balance: 5 });
    off();
    s.set({ balance: 9 });
    assert.deepEqual(seen, [0, 5]);
    s.set({ gamesState: [{ game_code: 'g', free_spins_left: 3, free_spin_bet: 1, free_spin_total_win: 0, free_spin_multiplier: 0 }] });
    assert.equal(s.gameState('g')?.free_spins_left, 3);
    assert.equal(s.state.balance, 9);
});

test('dateTime shows local minutes; bad input is empty', () => {
    const d = new Date(2026, 11, 1, 9, 5); // local time
    assert.equal(dateTime(d.toISOString()), '2026-12-01 09:05');
    assert.equal(dateTime(''), '');
    assert.equal(dateTime(undefined), '');
    assert.equal(dateTime('nope'), '');
});

test('pageCount', () => {
    assert.equal(pageCount(0, 20), 1);
    assert.equal(pageCount(41, 20), 3);
});

test('store.when: now, later, or false once the time is up', async () => {
    const s = new Store();
    assert.equal(await s.when((st) => st.balance === 0, 50), true, 'holds already');
    const later = s.when((st) => st.conn === 'open', 1000);
    s.set({ conn: 'connecting' });
    s.set({ conn: 'open' });
    assert.equal(await later, true);
    assert.equal(await s.when((st) => st.balance > 0, 20), false, 'never held');
    const seen: number[] = [];
    s.subscribe((st) => seen.push(st.balance)); // the waiters left: only this listener is called
    s.set({ balance: 7 });
    assert.deepEqual(seen, [0, 7]);
});
