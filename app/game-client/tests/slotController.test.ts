import assert from 'node:assert/strict';
import { beforeEach, test } from 'node:test';

import { Store } from '../assets/scripts/core/Store';
import { ApiError } from '../assets/scripts/net/errors';
import type { FreeSpinInfo, SpinResult } from '../assets/scripts/net/protocol/messages';
import { AUTO_STOP_WIN_X, Banner, SlotController, Snapshot } from '../assets/scripts/slot/SlotController';

const GAME = 'cosmic-cascade';
const flush = () => new Promise<void>((r) => setImmediate(r));

interface Call { reqId: string; bet: number }

let store: Store;
let calls: Call[];
let results: (SpinResult | Error)[];
let banners: Banner[];
let errors: string[];
let renders: Snapshot[];
let balanceDuringPlay: number[];
let ctrl: SlotController;
let seq: number;

function res(over: Partial<SpinResult> & { free_spin?: FreeSpinInfo }): SpinResult {
    return {
        req_id: '', round_id: '1', bet: 100, is_free_spin: false, grid: [], cascades: null, multipliers: null,
        multiplier_total: 0, base_win: 0, scatter_win: 0, total_win: 0, scatters: 0, max_win: false,
        balance: 0, ...over,
    };
}

function make(): SlotController {
    return new SlotController({
        gameCode: GAME, store,
        spin: async (reqId, _code, bet) => {
            calls.push({ reqId, bet });
            const next = results.shift();
            if (!next) throw new Error('no result queued');
            if (next instanceof Error) throw next;
            return next;
        },
        presenter: {
            render: (s) => renders.push(s),
            play: async () => { balanceDuringPlay.push(ctrl.snapshot.balance); },
            banner: async (b) => { banners.push(b); },
            error: (code) => errors.push(code),
        },
        newReqId: () => `req${++seq}`,
        wait: async () => undefined,
    });
}

/** Waits until the controller is idle. */
async function settle(): Promise<void> {
    for (let i = 0; i < 200 && ctrl.locked; i++) await flush();
    await flush();
}

beforeEach(() => {
    store = new Store();
    store.set({ balance: 10_000 });
    calls = []; results = []; banners = []; errors = []; renders = []; balanceDuringPlay = [];
    seq = 0;
    ctrl = make();
});

test('a single spin: bet sent with a fresh req_id; the win stays hidden during playback', async () => {
    ctrl.init([100, 200, 500], 200);
    results.push(res({ bet: 200, total_win: 500, balance: 10_300 }));
    ctrl.spin();
    await settle();
    assert.deepEqual(calls, [{ reqId: 'req1', bet: 200 }]);
    assert.deepEqual(balanceDuringPlay, [9_800]); // bet taken, win not shown yet
    assert.equal(ctrl.snapshot.balance, 10_300);
    assert.equal(ctrl.snapshot.lastWin, 500);
    assert.equal(ctrl.snapshot.busy, false);
});

test('a Welcome balance pushed while the result is pending does not show the win early', async () => {
    let release!: (r: SpinResult) => void;
    const shown: number[] = [];
    const c = new SlotController({
        gameCode: GAME, store,
        spin: (reqId, _code, bet) => { calls.push({ reqId, bet }); return new Promise((r) => { release = r; }); },
        presenter: {
            render: (s) => shown.push(s.balance),
            play: async () => { balanceDuringPlay.push(c.snapshot.balance); },
            banner: async () => undefined, error: (code) => errors.push(code),
        },
        newReqId: () => 'reqWELCOME1', wait: async () => undefined,
    });
    c.init([100]);
    c.spin();
    // reconnect: the server had already settled the spin (bet 100, win 500)
    store.set({ balance: 10_400 });
    assert.equal(c.snapshot.balance, 10_000);
    release(res({ total_win: 500, balance: 10_400 }));
    for (let i = 0; i < 20 && c.locked; i++) await flush();
    assert.deepEqual(balanceDuringPlay, [9_900]);
    assert.equal(c.snapshot.balance, 10_400);
    // shown in order: before the spin, during playback (win held back), after it
    assert.ok(shown.indexOf(9_900) >= 0 && shown.indexOf(10_400) > shown.indexOf(9_900), `shown: ${shown}`);
});

test('bet changes are clamped to the options', () => {
    ctrl.init([100, 200]);
    ctrl.changeBet(-1);
    assert.equal(ctrl.snapshot.bet, 100);
    ctrl.changeBet(+5);
    assert.equal(ctrl.snapshot.bet, 200);
});

test('auto play runs the chosen count, each spin with its own req_id', async () => {
    ctrl.init([100]);
    for (let i = 0; i < 3; i++) results.push(res({ balance: 10_000 - 100 * (i + 1) }));
    ctrl.startAuto(3);
    await settle();
    assert.deepEqual(calls.map((c) => c.reqId), ['req1', 'req2', 'req3']);
    assert.equal(ctrl.snapshot.auto, 0);
});

test('auto play stops on a big win', async () => {
    ctrl.init([100]);
    results.push(res({ balance: 9_900 }), res({ total_win: AUTO_STOP_WIN_X * 100, balance: 11_800 }), res({}));
    ctrl.startAuto(10);
    await settle();
    assert.equal(calls.length, 2);
    assert.equal(ctrl.snapshot.auto, 0);
});

test('auto play stops when the balance no longer covers the bet', async () => {
    store.set({ balance: 250 });
    ctrl.init([100]);
    results.push(res({ balance: 150 }), res({ balance: 50 }), res({}));
    ctrl.startAuto(10);
    await settle();
    assert.equal(calls.length, 2);
    assert.deepEqual(errors, ['InsufficientBalance']);
});

test('a spin error stops auto play and is reported by code', async () => {
    ctrl.init([100]);
    results.push(new ApiError('Maintenance', 'paused'));
    ctrl.startAuto(10);
    await settle();
    assert.deepEqual(errors, ['Maintenance']);
    assert.equal(ctrl.snapshot.auto, 0);
    assert.equal(ctrl.locked, false);
});

test('free spins: a trigger stops auto, the feature plays itself at the trigger bet, then ends', async () => {
    ctrl.init([100, 500], 500);
    results.push(
        res({ bet: 500, total_win: 1_500, balance: 11_000, free_spin: { triggered: true, added: 2, left: 2, total_win: 1_500, accumulated_multiplier: 0 } }),
        res({ bet: 500, is_free_spin: true, total_win: 200, balance: 11_200, free_spin: { triggered: false, added: 0, left: 1, total_win: 1_700, accumulated_multiplier: 3 } }),
        res({ bet: 500, is_free_spin: true, total_win: 300, balance: 11_500, free_spin: { triggered: false, added: 0, left: 0, total_win: 2_000, accumulated_multiplier: 3 } }),
    );
    ctrl.startAuto(50);
    await settle();
    assert.deepEqual(calls.map((c) => c.bet), [500, 500, 500]);
    assert.deepEqual(banners, [{ kind: 'freeStart', spins: 2 }, { kind: 'freeEnd', win: 2_000 }]);
    assert.equal(ctrl.snapshot.auto, 0);
    assert.equal(ctrl.snapshot.free, null);
    assert.equal(store.gameState(GAME), undefined);
    // during the feature the store carried the free spin state for the lobby
    assert.ok(renders.some((s) => s.free?.left === 1 && s.free.multiplier === 3));
});

test('free spins: a retrigger shows how many spins were added', async () => {
    ctrl.init([100]);
    results.push(
        res({ free_spin: { triggered: true, added: 10, left: 10, total_win: 0, accumulated_multiplier: 0 }, balance: 9_900 }),
        res({ is_free_spin: true, free_spin: { triggered: false, added: 5, left: 14, total_win: 0, accumulated_multiplier: 0 }, balance: 9_900 }),
        new ApiError('ConnectionClosed', 'stopped'),
    );
    ctrl.spin();
    await settle();
    assert.deepEqual(banners.map((b) => b.kind), ['freeStart', 'freeMore']);
    assert.equal(ctrl.snapshot.free?.left, 14);
    assert.equal(store.gameState(GAME)?.free_spins_left, 14);
});

test('free spins left from an earlier session resume at their own bet', async () => {
    store.set({ gamesState: [{ game_code: GAME, free_spins_left: 1, free_spin_bet: 300, free_spin_total_win: 900, free_spin_multiplier: 4 }] });
    results.push(res({ bet: 300, is_free_spin: true, balance: 10_000, free_spin: { triggered: false, added: 0, left: 0, total_win: 900, accumulated_multiplier: 4 } }));
    ctrl.init([100, 200]);
    await settle();
    assert.deepEqual(banners, [{ kind: 'freeResume', spins: 1 }, { kind: 'freeEnd', win: 900 }]);
    assert.deepEqual(calls.map((c) => c.bet), [300]);
});

test('controls are ignored while spinning, and dispose stops the loop', async () => {
    ctrl.init([100, 200]);
    let release!: () => void;
    const gate = new Promise<void>((r) => { release = r; });
    results.push(res({ balance: 9_900 }));
    const slow = new SlotController({
        gameCode: GAME, store,
        spin: async (reqId, _c, bet) => { calls.push({ reqId, bet }); await gate; return results.shift() as SpinResult; },
        presenter: { render: () => undefined, play: async () => undefined, banner: async () => undefined, error: (c) => errors.push(c) },
        newReqId: () => 'x'.repeat(24), wait: async () => undefined,
    });
    slow.init([100, 200]);
    slow.startAuto(10);
    slow.spin();
    slow.changeBet(1);
    assert.equal(calls.length, 1);
    assert.equal(slow.snapshot.bet, 100);
    slow.dispose();
    release();
    await flush();
    await flush();
    assert.equal(calls.length, 1);
    assert.equal(slow.locked, false);
});
