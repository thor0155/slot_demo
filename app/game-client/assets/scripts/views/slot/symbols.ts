// Symbols drawn with Graphics: simple shapes, no art assets (the client is a
// functional demo; see docs/05-game-client.md).
import { Color, Graphics, Label, Node } from 'cc';

import { isOrb, orbValue, Sym } from '../../slot/grid';
import { Colors } from '../../ui/theme';
import { label, makeNode } from '../../ui/widgets';

const rgb = (r: number, g: number, b: number) => new Color(r, g, b, 255);

const tile = rgb(30, 26, 62);
const crystal: Record<number, Color> = {
    [Sym.CrystalBlue]: rgb(80, 160, 255),
    [Sym.CrystalGreen]: rgb(80, 220, 140),
    [Sym.CrystalPurple]: rgb(180, 110, 255),
    [Sym.CrystalRed]: rgb(255, 90, 110),
};

/** Short names for the paytable and for tests. */
export const SYMBOL_NAMES: Record<number, string> = {
    [Sym.CrystalBlue]: 'Blue', [Sym.CrystalGreen]: 'Green', [Sym.CrystalPurple]: 'Purple', [Sym.CrystalRed]: 'Red',
    [Sym.Planet]: 'Planet', [Sym.Comet]: 'Comet', [Sym.Rocket]: 'Rocket', [Sym.UFO]: 'UFO', [Sym.Star]: 'Star',
    [Sym.Scatter]: 'Black hole',
};

function star(g: Graphics, cx: number, cy: number, outer: number, inner: number): void {
    for (let i = 0; i < 10; i++) {
        const r = i % 2 === 0 ? outer : inner;
        const a = Math.PI / 2 + (i * Math.PI) / 5;
        const x = cx + r * Math.cos(a);
        const y = cy + r * Math.sin(a);
        if (i === 0) g.moveTo(x, y);
        else g.lineTo(x, y);
    }
    g.close();
}

/** Draws one cell's symbol centred at (0, 0) into g, s = cell size. */
function draw(g: Graphics, cell: number, s: number): void {
    const h = s / 2;
    g.fillColor = tile;
    g.roundRect(-h + 3, -h + 3, s - 6, s - 6, 12);
    g.fill();
    const r = s * 0.3;
    if (isOrb(cell)) {
        g.fillColor = Colors.gold;
        g.circle(0, 0, r * 1.15);
        g.fill();
        g.lineWidth = 4;
        g.strokeColor = rgb(255, 245, 200);
        g.circle(0, 0, r * 1.15);
        g.stroke();
        return;
    }
    switch (cell) {
        case Sym.CrystalBlue: case Sym.CrystalGreen: case Sym.CrystalPurple: case Sym.CrystalRed:
            g.fillColor = crystal[cell];
            g.moveTo(0, r * 1.2); g.lineTo(r, 0); g.lineTo(0, -r * 1.2); g.lineTo(-r, 0); g.close();
            g.fill();
            break;
        case Sym.Planet:
            g.fillColor = rgb(90, 200, 230);
            g.circle(0, 0, r * 0.9);
            g.fill();
            g.lineWidth = 5;
            g.strokeColor = Colors.gold;
            g.ellipse(0, 0, r * 1.45, r * 0.4);
            g.stroke();
            break;
        case Sym.Comet:
            g.fillColor = rgb(120, 220, 255);
            g.moveTo(r * 0.5, r * 0.5); g.lineTo(-r * 1.2, r * 0.9); g.lineTo(r * 0.1, -r * 0.1); g.close();
            g.fill();
            g.fillColor = rgb(230, 250, 255);
            g.circle(r * 0.35, -r * 0.35, r * 0.55);
            g.fill();
            break;
        case Sym.Rocket:
            g.fillColor = rgb(235, 235, 245);
            g.roundRect(-r * 0.4, -r * 0.8, r * 0.8, r * 1.4, 6);
            g.fill();
            g.fillColor = rgb(255, 90, 110);
            g.moveTo(-r * 0.4, r * 0.6); g.lineTo(0, r * 1.25); g.lineTo(r * 0.4, r * 0.6); g.close();
            g.fill();
            g.moveTo(-r * 0.4, -r * 0.8); g.lineTo(-r * 0.85, -r * 1.1); g.lineTo(-r * 0.4, -r * 0.2); g.close();
            g.fill();
            g.moveTo(r * 0.4, -r * 0.8); g.lineTo(r * 0.85, -r * 1.1); g.lineTo(r * 0.4, -r * 0.2); g.close();
            g.fill();
            break;
        case Sym.UFO:
            g.fillColor = rgb(160, 255, 200);
            g.ellipse(0, r * 0.25, r * 0.55, r * 0.5);
            g.fill();
            g.fillColor = rgb(170, 170, 200);
            g.ellipse(0, -r * 0.1, r * 1.3, r * 0.42);
            g.fill();
            break;
        case Sym.Star:
            g.fillColor = Colors.gold;
            star(g, 0, 0, r * 1.25, r * 0.55);
            g.fill();
            break;
        case Sym.Scatter:
            g.fillColor = rgb(5, 0, 15);
            g.circle(0, 0, r * 1.2);
            g.fill();
            g.lineWidth = 6;
            g.strokeColor = rgb(190, 90, 255);
            g.circle(0, 0, r * 1.2);
            g.stroke();
            g.lineWidth = 3;
            g.strokeColor = rgb(255, 140, 220);
            g.circle(0, 0, r * 0.7);
            g.stroke();
            break;
        default:
            break;
    }
}

/** A node showing one cell (symbol or multiplier orb). */
export function symbolNode(parent: Node, cell: number, size: number): Node {
    const n = makeNode(`Cell:${cell}`, parent, size, size);
    draw(n.addComponent(Graphics), cell, size);
    if (isOrb(cell)) {
        const l: Label = label(n, `×${orbValue(cell)}`, { size: 26, bold: true, color: Colors.bg, width: size - 20 });
        l.node.name = 'OrbValue';
    }
    return n;
}
