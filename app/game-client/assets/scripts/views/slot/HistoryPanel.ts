// The in-game bet history: the player's rounds of this game, 10 per page. A
// round opens its detail with the starting grid. The platform site lists the
// same rounds as money (bet, win, time); the grid is game detail and stays
// here (docs/11-platform-web.md).
import { Node } from 'cc';

import type { Round } from '../../api/gameApi';
import type { AppContext } from '../../core/context';
import { credits, dateTime, pageCount } from '../../core/format';
import { errorText, t } from '../../core/i18n';
import { errorCode } from '../../net/errors';
import type { ListResult } from '../../net/http';
import { CELLS, posOf, REELS, ROWS } from '../../slot/grid';
import { Colors, DESIGN_H, DESIGN_W, FontSize } from '../../ui/theme';
import { blocker, button, Cell, Column, label, makeNode, panel, setPos, table, UIButton } from '../../ui/widgets';
import { symbolNode } from './symbols';

const PAGE_SIZE = 10;
const ROW_H = 38;
const W = 1040;
const H = 640;

export class HistoryPanel {
    readonly layer: Node;
    private rows!: Node;
    private pageLabel!: ReturnType<typeof label>;
    private prev!: UIButton;
    private next!: UIButton;
    private page = 1;
    private pages = 1;
    private seq = 0;

    constructor(private readonly ctx: AppContext, parent: Node) {
        this.layer = makeNode('History', parent, DESIGN_W, DESIGN_H);
        blocker(this.layer, DESIGN_W, DESIGN_H);
        const box = panel(this.layer, W, H);
        const title = label(box, t('history.title'), { size: FontSize.heading, bold: true, width: 600 });
        setPos(title.node, 0, H / 2 - 40);

        this.rows = makeNode('Rows', box, W - 80, H - 200);
        setPos(this.rows, 0, H / 2 - 90);

        const y = -H / 2 + 40;
        this.prev = button(box, t('list.prev'), 140, 44, () => void this.load(this.page - 1), 'secondary', FontSize.small);
        setPos(this.prev.node, -330, y);
        this.next = button(box, t('list.next'), 140, 44, () => void this.load(this.page + 1), 'secondary', FontSize.small);
        setPos(this.next.node, -170, y);
        this.pageLabel = label(box, '', { size: FontSize.small, color: Colors.textDim, width: 200 });
        setPos(this.pageLabel.node, 30, y);
        const close = button(box, t('common.close'), 180, 48, () => this.layer.destroy());
        setPos(close.node, W / 2 - 130, y);
        void this.load(1);
    }

    private alive(): boolean {
        return this.layer.isValid;
    }

    private async load(page: number): Promise<void> {
        const seq = ++this.seq;
        let res: ListResult<Round>;
        try {
            res = await this.ctx.game.rounds({ page, size: PAGE_SIZE });
        } catch (err) {
            this.fail(err);
            return;
        }
        if (!this.alive() || seq !== this.seq) return; // closed, or a newer page was asked for
        this.page = res.page.page || page;
        this.pages = pageCount(res.page.total, res.page.size || PAGE_SIZE);
        this.rows.destroyAllChildren();
        table(this.rows, columns(), res.items.map((r) => this.row(r)), 0, ROW_H);
        if (res.items.length === 0) {
            const empty = label(this.rows, t('list.empty'), { size: FontSize.body, color: Colors.textDim, width: 400 });
            setPos(empty.node, 0, -ROW_H * 2);
        }
        this.pageLabel.string = t('list.page', { p: this.page, n: this.pages });
        this.prev.setEnabled(this.page > 1);
        this.next.setEnabled(this.page < this.pages);
    }

    private row(r: Round): Cell[] {
        return [
            dateTime(r.created_at),
            { text: r.id, onClick: () => void this.detail(r.id) },
            credits(r.bet),
            { text: credits(r.win), color: r.win > 0 ? Colors.gold : Colors.text },
            credits(r.balance_after),
            r.is_free_spin ? { text: t('rounds.free'), color: Colors.success } : '',
        ];
    }

    private async detail(id: string): Promise<void> {
        let r: Round;
        try {
            r = await this.ctx.game.round(id);
        } catch (err) {
            this.fail(err);
            return;
        }
        if (this.alive()) showRound(this.layer, r);
    }

    private fail(err: unknown): void {
        if (this.alive()) this.ctx.views.toast(errorText(errorCode(err)), 'error');
    }
}

function columns(): Column[] {
    return [
        { title: t('col.time'), width: 200 },
        { title: t('col.round'), width: 130, align: 'center' },
        { title: t('col.bet'), width: 150, align: 'right' },
        { title: t('col.win'), width: 150, align: 'right' },
        { title: t('col.balance'), width: 170, align: 'right' },
        { title: '', width: 110, align: 'center' },
    ];
}

/** A dialog with a round's starting grid and its outcome. */
function showRound(parent: Node, r: Round): void {
    const layer = makeNode('RoundDetail', parent, DESIGN_W, DESIGN_H);
    blocker(layer, DESIGN_W, DESIGN_H);
    const box = panel(layer, 820, 520);
    const title = label(box, t('rounds.title', { id: r.id }), { size: FontSize.heading, bold: true });
    setPos(title.node, 0, 220);
    const res = r.result;
    const lines = [
        dateTime(r.created_at),
        t('rounds.betWin', { bet: credits(res?.bet ?? r.bet), win: credits(r.win) }),
        r.is_free_spin ? t('rounds.free') : '',
        t('rounds.tumbles', { n: res?.cascades?.length ?? 0 }),
        res && res.multiplier_total > 0 ? t('rounds.multiplier', { n: res.multiplier_total }) : '',
        res && res.scatters > 0 ? t('rounds.scatters', { n: res.scatters }) : '',
        res?.free_spin && res.free_spin.added > 0 ? t('rounds.trigger', { n: res.free_spin.added }) : '',
    ].filter((s) => s);
    lines.forEach((s, i) => {
        const l = label(box, s, { size: FontSize.body, align: 'left', width: 340 });
        setPos(l.node, -380, 150 - i * 40);
    });

    const cell = 52;
    const caption = label(box, t('rounds.grid'), { size: FontSize.small, color: Colors.textDim, width: 320 });
    setPos(caption.node, 200, 165);
    const grid = res?.grid ?? [];
    if (grid.length === CELLS) {
        for (let reel = 0; reel < REELS; reel++) {
            for (let row = 0; row < ROWS; row++) {
                const n = symbolNode(box, grid[posOf(reel, row)], cell);
                setPos(n, 200 + (reel - (REELS - 1) / 2) * cell, 15 - (row - (ROWS - 1) / 2) * cell);
            }
        }
    }
    const ok = button(box, t('common.ok'), 200, 52, () => layer.destroy());
    setPos(ok.node, 0, -210);
}
