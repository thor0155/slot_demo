// Wallet history (ledger) and bet history (rounds): paged tables. A round
// opens a detail dialog with its starting grid and what it paid.
import { Node } from 'cc';

import type { Round } from '../../api/gameApi';
import type { LedgerEntry, LedgerType } from '../../api/platformApi';
import { credits, dateTime, pageCount, signedCredits } from '../../core/format';
import { t } from '../../core/i18n';
import type { ListResult } from '../../net/http';
import { CELLS, posOf, REELS, ROWS } from '../../slot/grid';
import { Colors, DESIGN_H, DESIGN_W, FontSize } from '../../ui/theme';
import { blocker, button, Cell, Column, label, makeNode, panel, setPos, table, UIButton } from '../../ui/widgets';
import { symbolNode } from '../slot/symbols';
import { CONTENT_H, CONTENT_W, Tab } from './Tab';

const PAGE_SIZE = 10;
const ROW_H = 38;

/** A paged table with Prev / Next. Subclasses fetch a page and turn entries into rows. */
abstract class PagedTab<T> extends Tab {
    protected page = 1;
    private pages = 1;
    private tableRoot!: Node;
    private pageLabel!: ReturnType<typeof label>;
    private prev!: UIButton;
    private next!: UIButton;
    private seq = 0;

    protected abstract columns(): Column[];
    protected abstract fetch(page: number): Promise<ListResult<T>>;
    protected abstract row(entry: T): Cell[];

    /** Extra controls above the table (filters); returns the table's top y. */
    protected header(_root: Node): number {
        return CONTENT_H / 2 - 30;
    }

    build(root: Node): void {
        const top = this.header(root);
        this.tableRoot = makeNode('Rows', root, CONTENT_W, CONTENT_H);
        setPos(this.tableRoot, 0, top);
        const y = -CONTENT_H / 2 + 30;
        this.prev = button(root, t('list.prev'), 140, 44, () => void this.load(this.page - 1), 'secondary', FontSize.small);
        setPos(this.prev.node, -200, y);
        this.next = button(root, t('list.next'), 140, 44, () => void this.load(this.page + 1), 'secondary', FontSize.small);
        setPos(this.next.node, 200, y);
        this.pageLabel = label(root, '', { size: FontSize.small, color: Colors.textDim, width: 200 });
        setPos(this.pageLabel.node, 0, y);
        void this.load(1);
    }

    protected async load(page: number): Promise<void> {
        const seq = ++this.seq;
        let res: ListResult<T>;
        try {
            res = await this.fetch(page);
        } catch (err) {
            this.fail(err);
            return;
        }
        if (!this.alive() || seq !== this.seq) return; // left, or a newer page was asked for
        this.page = res.page.page || page;
        this.pages = pageCount(res.page.total, res.page.size || PAGE_SIZE);
        this.tableRoot.destroyAllChildren();
        table(this.tableRoot, this.columns(), res.items.map((e) => this.row(e)), 0, ROW_H);
        if (res.items.length === 0) {
            const empty = label(this.tableRoot, t('list.empty'), { size: FontSize.body, color: Colors.textDim, width: 400 });
            setPos(empty.node, 0, -ROW_H * 2);
        }
        this.pageLabel.string = t('list.page', { p: this.page, n: this.pages });
        this.prev.setEnabled(this.page > 1);
        this.next.setEnabled(this.page < this.pages);
    }
}

const LEDGER_TYPES: (LedgerType | null)[] = [null, 'bet', 'payout', 'bet_rollback', 'deposit', 'signup_bonus', 'admin_adjust'];

export class LedgerTab extends PagedTab<LedgerEntry> {
    private type: LedgerType | null = null;
    private filters: { type: LedgerType | null; b: UIButton }[] = [];

    protected header(root: Node): number {
        const top = CONTENT_H / 2 - 30;
        const w = 140;
        LEDGER_TYPES.forEach((type, i) => {
            const text = type ? t(`ledger.type.${type}` as const) : t('ledger.all');
            const b = button(root, text, w, 40, () => this.filter(type), 'secondary', FontSize.small);
            setPos(b.node, (i - (LEDGER_TYPES.length - 1) / 2) * (w + 12), top);
            this.filters.push({ type, b });
        });
        this.mark();
        return top - 60;
    }

    private filter(type: LedgerType | null): void {
        this.type = type;
        this.mark();
        void this.load(1);
    }

    private mark(): void {
        for (const f of this.filters) f.b.label.color = f.type === this.type ? Colors.gold : Colors.primaryText;
    }

    protected columns(): Column[] {
        return [
            { title: t('col.time'), width: 220 },
            { title: t('col.type'), width: 200 },
            { title: t('col.amount'), width: 200, align: 'right' },
            { title: t('col.balance'), width: 220, align: 'right' },
        ];
    }

    protected fetch(page: number): Promise<ListResult<LedgerEntry>> {
        return this.ctx.platform.ledger({ page, size: PAGE_SIZE, type: this.type ?? undefined });
    }

    protected row(e: LedgerEntry): Cell[] {
        const known = LEDGER_TYPES.includes(e.type);
        return [
            dateTime(e.created_at),
            known ? t(`ledger.type.${e.type}` as const) : e.type,
            { text: signedCredits(e.amount), color: e.amount >= 0 ? Colors.success : Colors.danger },
            credits(e.balance_after),
        ];
    }
}

export class RoundsTab extends PagedTab<Round> {
    protected columns(): Column[] {
        return [
            { title: t('col.time'), width: 200 },
            { title: t('col.round'), width: 130, align: 'center' },
            { title: t('col.bet'), width: 150, align: 'right' },
            { title: t('col.win'), width: 150, align: 'right' },
            { title: t('col.balance'), width: 170, align: 'right' },
            { title: '', width: 110, align: 'center' },
        ];
    }

    protected fetch(page: number): Promise<ListResult<Round>> {
        return this.ctx.game.rounds({ page, size: PAGE_SIZE });
    }

    protected row(r: Round): Cell[] {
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
        if (this.alive()) showRound(this.ctx.views.view!.root, r);
    }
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
