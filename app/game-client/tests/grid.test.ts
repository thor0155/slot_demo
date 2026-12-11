import assert from 'node:assert/strict';
import { test } from 'node:test';

import type { Cascade, SpinResult } from '../assets/scripts/net/protocol/messages';
import { CELLS, playback, posOf, ROWS, Sym, tumble } from '../assets/scripts/slot/grid';

// A grid of one symbol (Planet by default) except the cells listed.
function gridWith(cells: Record<number, number>, fill: number = Sym.Planet): number[] {
    return Array.from({ length: CELLS }, (_, i) => cells[i] ?? fill);
}

test('tumble: kept cells fall to the bottom in order, drops fill from the top', () => {
    // reel 0: rows 0..4 = 1,2,3,4,5; remove rows 1 and 3
    const before = gridWith({ 0: 1, 1: 2, 2: 3, 3: 4, 4: 5 });
    const c: Cascade = { wins: [], removed: [1, 3], drops: [[8, 9], [], [], [], [], []], grid_after: [] };
    const t = tumble(before, c);
    assert.deepEqual(t.after.slice(0, ROWS), [8, 9, 1, 3, 5]);
    assert.deepEqual(t.moves, [{ from: 0, to: 2 }, { from: 2, to: 3 }]); // row 4 stays put
    assert.deepEqual(t.enters, [{ to: 0, cell: 8, fromRow: -2 }, { to: 1, cell: 9, fromRow: -1 }]);
    assert.deepEqual(t.after.slice(ROWS), before.slice(ROWS));
});

test('tumble: a reel with nothing removed does not move', () => {
    const before = gridWith({});
    const c: Cascade = { wins: [], removed: [posOf(5, 4)], drops: [[], [], [], [], [], [7]], grid_after: [] };
    const t = tumble(before, c);
    assert.deepEqual(t.moves.map((m) => m.to), [posOf(5, 1), posOf(5, 2), posOf(5, 3), posOf(5, 4)]);
    assert.equal(t.after[posOf(5, 0)], 7);
    assert.equal(t.enters.length, 1);
});

function result(over: Partial<SpinResult>): SpinResult {
    return {
        req_id: 'r', round_id: '1', bet: 100, is_free_spin: false, grid: gridWith({}), cascades: null,
        multipliers: null, multiplier_total: 0, base_win: 0, scatter_win: 0, total_win: 0, scatters: 0,
        max_win: false, balance: 1000, ...over,
    };
}

test('playback: a losing spin is just the grid', () => {
    const steps = playback(result({}));
    assert.deepEqual(steps.map((s) => s.kind), ['grid']);
});

test('playback: cascades, multiplier and scatter in order, using the server grid_after', () => {
    const grid = gridWith({ 0: Sym.Scatter, 7: 1002 });
    const serverAfter = gridWith({ 0: Sym.Scatter, 7: 1002, 29: Sym.Star });
    const r = result({
        grid,
        cascades: [
            { wins: [{ symbol: Sym.Planet, count: 8, amount: 100, positions: [1, 2] }], removed: [1, 2],
                drops: [[3, 4], [], [], [], [], []], grid_after: serverAfter },
            { wins: [{ symbol: Sym.Planet, count: 9, amount: 50, positions: [3] },
                { symbol: Sym.Star, count: 8, amount: 25, positions: [29] }], removed: [3, 29],
            drops: [[5], [], [], [], [], [6]], grid_after: [] },
        ],
        multipliers: [{ pos: 7, value: 2 }], multiplier_total: 2, base_win: 350, scatter_win: 300, total_win: 650,
    });
    const steps = playback(r);
    assert.deepEqual(steps.map((s) => s.kind), ['grid', 'win', 'tumble', 'win', 'tumble', 'multiplier', 'scatter']);
    assert.deepEqual(steps[1], { kind: 'win', positions: [1, 2], amount: 100, total: 100 });
    assert.equal((steps[3] as { total: number }).total, 175);
    assert.deepEqual((steps[2] as { grid: number[] }).grid, serverAfter);
    assert.deepEqual(steps[5], { kind: 'multiplier', orbs: [7], multiplier: 2, win: 350 });
    const scatter = steps[6] as { positions: number[]; amount: number };
    assert.deepEqual(scatter.positions, [1]); // the scatter fell one row in the second tumble
    assert.equal(scatter.amount, 300);
});
