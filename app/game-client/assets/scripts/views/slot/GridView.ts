// The 6×5 grid: one node per cell, animated with plain tweens (drop in,
// highlight, remove, fall). It shows what the server decided and never
// computes a win itself.
import { Graphics, Mask, Node, tween, Vec3 } from 'cc';

import { CELLS, REELS, reelOf, rowOf, ROWS, Tumble } from '../../slot/grid';
import { Colors } from '../../ui/theme';
import { drawBox, makeNode } from '../../ui/widgets';
import { symbolNode } from './symbols';

/** Resolves when a tween on target finishes. */
function play(target: Node, seconds: number, props: { position?: Vec3; scale?: Vec3 }, easing: 'quadIn' | 'quadOut' | 'backOut' = 'quadOut'): Promise<void> {
    return new Promise((done) => {
        tween(target).to(seconds, props, { easing }).call(() => done()).start();
    });
}

export class GridView {
    readonly node: Node;
    private readonly layer: Node;
    private readonly pitch: number;
    private cells: (Node | null)[] = new Array(CELLS).fill(null);
    private grid: number[] = [];
    /** 1 = normal speed; turbo makes it smaller. */
    speed = 1;

    constructor(parent: Node, private readonly size: number, gap: number) {
        this.pitch = size + gap;
        const w = REELS * this.pitch + gap;
        const h = ROWS * this.pitch + gap;
        this.node = makeNode('Grid', parent, w, h);
        drawBox(this.node, Colors.panel, 16, Colors.panelBorder);
        // Cells falling in from above are clipped to the grid.
        const clip = makeNode('Clip', this.node, w - 4, h - 4);
        clip.addComponent(Graphics);
        clip.addComponent(Mask).type = Mask.Type.GRAPHICS_RECT;
        this.layer = makeNode('Cells', clip, w, h);
    }

    /** The cell value at each position, as shown. */
    get shown(): number[] {
        return this.grid.slice();
    }

    private at(pos: number, rowOffset = 0): Vec3 {
        return new Vec3((reelOf(pos) - (REELS - 1) / 2) * this.pitch, ((ROWS - 1) / 2 - rowOf(pos) - rowOffset) * this.pitch, 0);
    }

    private t(seconds: number): number {
        return seconds * this.speed;
    }

    private place(pos: number, cell: number, rowOffset = 0): Node {
        const n = symbolNode(this.layer, cell, this.size);
        n.setPosition(this.at(pos, rowOffset));
        this.cells[pos] = n;
        return n;
    }

    /** Shows a grid at once. */
    set(grid: number[]): void {
        this.layer.destroyAllChildren();
        this.grid = grid.slice();
        grid.forEach((c, p) => this.place(p, c));
    }

    /** The old cells fall out, the new grid falls in, reel by reel. */
    async drop(grid: number[]): Promise<void> {
        const out: Promise<void>[] = [];
        this.cells.forEach((n, p) => {
            if (!n) return;
            const delay = reelOf(p) * this.t(0.04);
            out.push(new Promise((done) => {
                tween(n).delay(delay).by(this.t(0.22), { position: new Vec3(0, -ROWS * this.pitch, 0) }, { easing: 'quadIn' })
                    .call(() => { n.destroy(); done(); }).start();
            }));
        });
        await Promise.all(out);
        this.grid = grid.slice();
        const falls: Promise<void>[] = [];
        for (let p = 0; p < CELLS; p++) {
            const n = this.place(p, grid[p], -ROWS); // starts one grid height above
            const delay = reelOf(p) * this.t(0.06);
            falls.push(new Promise((done) => {
                tween(n).delay(delay).to(this.t(0.3), { position: this.at(p) }, { easing: 'quadIn' }).call(() => done()).start();
            }));
        }
        await Promise.all(falls);
    }

    /** Pulses the given cells. */
    async highlight(positions: number[]): Promise<void> {
        const nodes = positions.map((p) => this.cells[p]).filter((n): n is Node => !!n);
        for (const n of nodes) {
            const ring = makeNode('Ring', n, this.size - 4, this.size - 4);
            const g = ring.addComponent(Graphics);
            g.lineWidth = 4;
            g.strokeColor = Colors.gold;
            g.roundRect(-(this.size - 4) / 2, -(this.size - 4) / 2, this.size - 4, this.size - 4, 12);
            g.stroke();
        }
        const up = new Vec3(1.12, 1.12, 1);
        await Promise.all(nodes.map((n) => play(n, this.t(0.18), { scale: up })));
        await Promise.all(nodes.map((n) => play(n, this.t(0.18), { scale: Vec3.ONE })));
    }

    /** Removes the winning cells, lets the rest fall and the new ones drop in. */
    async tumble(tm: Tumble, grid: number[], removed: number[]): Promise<void> {
        await Promise.all(removed.map((p) => {
            const n = this.cells[p];
            this.cells[p] = null;
            if (!n) return Promise.resolve();
            return play(n, this.t(0.15), { scale: new Vec3(0, 0, 1) }, 'quadIn').then(() => n.destroy());
        }));
        const next: (Node | null)[] = this.cells.slice();
        const anims: Promise<void>[] = [];
        for (const m of tm.moves) {
            const n = this.cells[m.from];
            if (!n) continue;
            if (next[m.from] === n) next[m.from] = null;
            next[m.to] = n;
            anims.push(play(n, this.t(0.25), { position: this.at(m.to) }, 'quadIn'));
        }
        this.cells = next;
        for (const e of tm.enters) {
            const n = this.place(e.to, e.cell, e.fromRow - rowOf(e.to));
            anims.push(play(n, this.t(0.3), { position: this.at(e.to) }, 'quadIn'));
        }
        await Promise.all(anims);
        // Snap to the server's grid in case it differs from the animated one.
        const drift = grid.some((c, p) => c !== tm.after[p]);
        this.grid = grid.slice();
        if (drift) this.set(grid);
    }

    /** Draws attention to cells without removing them (orbs, scatters). */
    async pulse(positions: number[]): Promise<void> {
        await this.highlight(positions);
        for (const p of positions) this.cells[p]?.getChildByName('Ring')?.destroy();
    }
}
