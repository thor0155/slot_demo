// The game rules screen: the pages of slot/rules.ts, one at a time, with
// ‹ Previous and Next ›. Opened from the slot screen's Rules button, at the
// current bet.
import { Node, UITransform } from 'cc';

import type { GameDetail } from '../../api/gameApi';
import { CLIENT_VERSION } from '../../config';
import { t } from '../../core/i18n';
import { RulesBlock, RulesPage, rulesPages } from '../../slot/rules';
import { Colors, DESIGN_H, DESIGN_W, FontSize } from '../../ui/theme';
import { blocker, button, label, makeNode, panel, setPos, UIButton } from '../../ui/widgets';
import { SYMBOL_NAMES, symbolNode } from './symbols';

const W = 1040;
const H = 640;
const TEXT_W = W - 120;
const PAY_ROW_H = 34;
const PAY_COLS = [-300, -60, 100, 260]; // symbol, then the three count bands

export class RulesPanel {
    readonly layer: Node;
    private readonly pages: RulesPage[];
    private body!: Node;
    private heading!: ReturnType<typeof label>;
    private pageLabel!: ReturnType<typeof label>;
    private prev!: UIButton;
    private next!: UIButton;
    private page = 0;

    constructor(parent: Node, detail: GameDetail, bet: number) {
        this.pages = rulesPages(detail, bet, CLIENT_VERSION);
        this.layer = makeNode('Rules', parent, DESIGN_W, DESIGN_H);
        blocker(this.layer, DESIGN_W, DESIGN_H);
        const box = panel(this.layer, W, H);
        const title = label(box, t('rules.title'), { size: FontSize.small, color: Colors.textDim, width: 600 });
        setPos(title.node, 0, H / 2 - 30);
        this.heading = label(box, '', { size: FontSize.heading, bold: true, width: 700 });
        setPos(this.heading.node, 0, H / 2 - 68);
        this.body = makeNode('Page', box, W - 80, H - 200);
        setPos(this.body, 0, 0);

        const y = -H / 2 + 40;
        this.prev = button(box, t('list.prev'), 140, 44, () => this.show(this.page - 1), 'secondary', FontSize.small);
        setPos(this.prev.node, -330, y);
        this.next = button(box, t('list.next'), 140, 44, () => this.show(this.page + 1), 'secondary', FontSize.small);
        setPos(this.next.node, -170, y);
        this.pageLabel = label(box, '', { size: FontSize.small, color: Colors.textDim, width: 200 });
        setPos(this.pageLabel.node, 30, y);
        const close = button(box, t('common.close'), 180, 48, () => this.layer.destroy());
        setPos(close.node, W / 2 - 130, y);
        this.show(0);
    }

    private show(i: number): void {
        this.page = Math.max(0, Math.min(i, this.pages.length - 1));
        const p = this.pages[this.page];
        this.heading.string = p.title;
        this.body.destroyAllChildren();
        let top = (H - 200) / 2; // laid out downwards from the top of the page area
        for (const b of p.blocks) top = this.block(b, top) - 16;
        this.pageLabel.string = t('list.page', { p: this.page + 1, n: this.pages.length });
        this.prev.setEnabled(this.page > 0);
        this.next.setEnabled(this.page < this.pages.length - 1);
    }

    /** Lays a block out from y = top downwards; returns its bottom. */
    private block(b: RulesBlock, top: number): number {
        if (b.kind === 'text') {
            const l = label(this.body, b.text, { size: FontSize.small, color: Colors.text, width: TEXT_W, wrap: true, align: 'left' });
            const tr = l.node.getComponent(UITransform)!;
            tr.setAnchorPoint(0.5, 1);
            l.node.setPosition(0, top, 0);
            l.updateRenderData(true);
            return top - tr.height;
        }
        let y = top - PAY_ROW_H / 2;
        b.heads.forEach((h, i) => {
            const l = label(this.body, h, { size: FontSize.small, color: Colors.textDim, width: 140 });
            setPos(l.node, PAY_COLS[i], y);
        });
        for (const r of b.rows) {
            y -= PAY_ROW_H;
            const icon = symbolNode(this.body, r.id, 30);
            setPos(icon, PAY_COLS[0] - 50, y);
            const name = label(this.body, SYMBOL_NAMES[r.id] ?? '', { size: FontSize.small, align: 'left', width: 120 });
            setPos(name.node, PAY_COLS[0] + 30, y);
            r.pays.forEach((p, i) => {
                const l = label(this.body, p, { size: FontSize.small, width: 140 });
                setPos(l.node, PAY_COLS[i + 1], y);
            });
        }
        return y - PAY_ROW_H / 2;
    }
}
