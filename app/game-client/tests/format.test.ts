import assert from 'node:assert/strict';
import { test } from 'node:test';

import { credits, dateTime, groupSecret, pageCount, signedCredits, isEmail, isOtp, isStrongPassword, newReqId } from '../assets/scripts/core/format';
import { Store } from '../assets/scripts/core/Store';

test('credits formats cents', () => {
    assert.equal(credits(0), '0.00');
    assert.equal(credits(5), '0.05');
    assert.equal(credits(100), '1.00');
    assert.equal(credits(1_000_000), '10,000.00');
    assert.equal(credits(123_456_789), '1,234,567.89');
    assert.equal(credits(-250), '-2.50');
});

test('password policy mirrors the auth service', () => {
    assert.equal(isStrongPassword('abcdefg1'), true);
    assert.equal(isStrongPassword('abcdefgh'), false, 'no digit');
    assert.equal(isStrongPassword('12345678'), false, 'no letter');
    assert.equal(isStrongPassword('abc1'), false, 'too short');
    assert.equal(isStrongPassword('密碼密碼密碼密1'), true, 'Unicode letters count, length in characters');
    assert.equal(isStrongPassword('😀😀😀😀😀😀a1'), true, 'astral characters count once');
    assert.equal(isStrongPassword('a1'.repeat(64)), true);
    assert.equal(isStrongPassword('a1'.repeat(64) + 'x'), false, 'over 128');
});

test('email and code checks', () => {
    assert.equal(isEmail('a@b.cc'), true);
    assert.equal(isEmail('a@b'), false);
    assert.equal(isEmail('a b@c.dd'), false);
    assert.equal(isOtp('012345'), true);
    assert.equal(isOtp('12345'), false);
    assert.equal(isOtp('12345a'), false);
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

test('signedCredits marks gains', () => {
    assert.equal(signedCredits(150), '+1.50');
    assert.equal(signedCredits(-100), '-1.00');
    assert.equal(signedCredits(0), '0.00');
});

test('dateTime shows local minutes; bad input is empty', () => {
    const d = new Date(2026, 11, 1, 9, 5); // local time
    assert.equal(dateTime(d.toISOString()), '2026-12-01 09:05');
    assert.equal(dateTime(''), '');
    assert.equal(dateTime(undefined), '');
    assert.equal(dateTime('nope'), '');
});

test('groupSecret and pageCount', () => {
    assert.equal(groupSecret('JBSWY3DPEHPK3PXPAB'), 'JBSW Y3DP EHPK 3PXP AB');
    assert.equal(pageCount(0, 20), 1);
    assert.equal(pageCount(41, 20), 3);
});
