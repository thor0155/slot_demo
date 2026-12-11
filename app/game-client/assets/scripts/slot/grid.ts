// Grid geometry and tumble playback for Cosmic Cascade. Pure (no engine
// imports): the slot view animates what these functions compute, and the
// client never decides a win, it only replays the server's result.
import type { Cascade, SpinResult } from '../net/protocol/messages';

export const REELS = 6;
export const ROWS = 5;
export const CELLS = REELS * ROWS;

/** Symbol ids (backend slot/model.go); 1000+v is a multiplier orb worth ×v. */
export const Sym = {
    CrystalBlue: 1,
    CrystalGreen: 2,
    CrystalPurple: 3,
    CrystalRed: 4,
    Planet: 5,
    Comet: 6,
    Rocket: 7,
    UFO: 8,
    Star: 9,
    Scatter: 10,
} as const;

const ORB_BASE = 1000;

export const isOrb = (cell: number) => cell >= ORB_BASE;
export const orbValue = (cell: number) => cell - ORB_BASE;

/** Cells are reel-major: pos = reel*ROWS + row, row 0 at the top. */
export const reelOf = (pos: number) => Math.floor(pos / ROWS);
export const rowOf = (pos: number) => pos % ROWS;
export const posOf = (reel: number, row: number) => reel * ROWS + row;

/** A cell that stays on the grid and falls from one row to a lower one. */
export interface Move {
    from: number;
    to: number;
}

/** A new cell that falls in from above the grid. */
export interface Enter {
    to: number;
    cell: number;
    /** Row it starts from: -1 is just above the top row, -2 above that, … */
    fromRow: number;
}

export interface Tumble {
    moves: Move[];
    enters: Enter[];
    after: number[];
}

/**
 * The movement of one tumble: removed cells disappear, the cells above them
 * fall, and the reel's drops fill it from the top (backend slot.tumble).
 */
export function tumble(before: number[], c: Cascade): Tumble {
    const gone = new Set(c.removed);
    const moves: Move[] = [];
    const enters: Enter[] = [];
    const after = before.slice();
    for (let reel = 0; reel < REELS; reel++) {
        const kept: number[] = [];
        for (let row = 0; row < ROWS; row++) {
            if (!gone.has(posOf(reel, row))) kept.push(row);
        }
        const drops = c.drops?.[reel] ?? [];
        const fresh = ROWS - kept.length;
        // kept cells keep their order and settle at the bottom
        kept.forEach((row, i) => {
            const to = posOf(reel, fresh + i);
            after[to] = before[posOf(reel, row)];
            if (row !== fresh + i) moves.push({ from: posOf(reel, row), to });
        });
        for (let i = 0; i < fresh; i++) {
            const to = posOf(reel, i);
            after[to] = drops[i];
            enters.push({ to, cell: drops[i], fromRow: i - fresh });
        }
    }
    return { moves, enters, after };
}

export type Step =
    | { kind: 'grid'; grid: number[] }
    | { kind: 'win'; positions: number[]; amount: number; total: number }
    | { kind: 'tumble'; tumble: Tumble; grid: number[] }
    | { kind: 'multiplier'; orbs: number[]; multiplier: number; win: number }
    | { kind: 'scatter'; positions: number[]; amount: number };

/**
 * Turns a spin result into the steps the view plays in order. `total` of a
 * win step is the tumble win so far (before any multiplier).
 */
export function playback(r: SpinResult): Step[] {
    const steps: Step[] = [{ kind: 'grid', grid: r.grid.slice() }];
    let grid = r.grid.slice();
    let total = 0;
    for (const c of r.cascades ?? []) {
        const amount = c.wins.reduce((s, w) => s + w.amount, 0);
        total += amount;
        steps.push({ kind: 'win', positions: c.removed.slice(), amount, total });
        const t = tumble(grid, c);
        // The server's grid_after is the truth; the computed one only drives the animation.
        grid = c.grid_after?.length === CELLS ? c.grid_after.slice() : t.after;
        steps.push({ kind: 'tumble', tumble: t, grid });
    }
    if (r.multiplier_total > 0) {
        steps.push({
            kind: 'multiplier', orbs: (r.multipliers ?? []).map((o) => o.pos),
            multiplier: r.multiplier_total, win: r.base_win,
        });
    }
    if (r.scatter_win > 0) {
        const positions = grid.flatMap((c, i) => (c === Sym.Scatter ? [i] : []));
        steps.push({ kind: 'scatter', positions, amount: r.scatter_win });
    }
    return steps;
}
