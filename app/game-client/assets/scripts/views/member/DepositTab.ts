// Top-ups through the payment service: pick a pack, open the (mock)
// payment page, and watch the order until it is credited. The balance
// itself arrives as a BalanceUpdate push from game (App shows a toast).
import { Label, Node } from 'cc';

import type { Order, Pack } from '../../api/paymentApi';
import { credits, dateTime } from '../../core/format';
import { t } from '../../core/i18n';
import { isFinalOrder, OrderWatch } from '../../member/orderWatch';
import { Colors, FontSize } from '../../ui/theme';
import { button, Cell, drawBox, label, makeNode, panel, setPos, table, UIButton } from '../../ui/widgets';
import { CONTENT_H, CONTENT_W, Tab } from './Tab';

const statusText = (o: Order) => t(`order.${o.status}` as const);

export class DepositTab extends Tab {
    private status!: Node;
    private statusLabel!: Label;
    private openBtn!: UIButton;
    private history!: Node;
    private watch: OrderWatch | null = null;
    /** The order being paid, for UI tests. */
    order: Order | null = null;

    build(root: Node): void {
        const top = CONTENT_H / 2 - 30;
        const h = label(root, t('deposit.packs'), { size: FontSize.heading, bold: true, align: 'left' });
        setPos(h.node, -CONTENT_W / 2 + 20, top);
        const note = label(root, t('deposit.simulated'), { size: FontSize.small, color: Colors.textDim, align: 'right', width: 400 });
        setPos(note.node, CONTENT_W / 2 - 20, top);

        const packs = makeNode('Packs', root, CONTENT_W, 170);
        setPos(packs, 0, top - 110);

        this.status = makeNode('Order', root, CONTENT_W, 64);
        drawBox(this.status, Colors.secondary, 12);
        setPos(this.status, 0, top - 240);
        this.statusLabel = label(this.status, '', { size: FontSize.body, align: 'left', width: 560 });
        setPos(this.statusLabel.node, -CONTENT_W / 2 + 20, 0);
        this.openBtn = button(this.status, t('deposit.open'), 240, 46, () => this.openPayment(), 'primary', FontSize.small);
        setPos(this.openBtn.node, CONTENT_W / 2 - 140, 0);
        this.status.active = false;

        const hh = label(root, t('deposit.history'), { size: FontSize.body, bold: true, align: 'left' });
        setPos(hh.node, -CONTENT_W / 2 + 20, top - 305);
        this.history = makeNode('History', root, CONTENT_W, 200);
        setPos(this.history, 0, top - 345);

        this.onClose(() => this.watch?.cancel());
        void this.loadPacks(packs);
        void this.loadHistory();
    }

    private async loadPacks(parent: Node): Promise<void> {
        let list: Pack[];
        try {
            list = await this.ctx.payment.packs();
        } catch (err) {
            this.fail(err);
            return;
        }
        if (!this.alive()) return;
        const w = 210;
        const gap = 20;
        list.slice(0, 4).forEach((p, i) => {
            const card = panel(parent, w, 160, Colors.secondary, 14);
            setPos(card, (i - (Math.min(list.length, 4) - 1) / 2) * (w + gap), 0);
            const c = label(card, credits(p.credits), { size: 26, bold: true, color: Colors.gold });
            setPos(c.node, 0, 45);
            const price = label(card, t('deposit.price', { n: p.price }), { size: FontSize.body, width: w - 20 });
            setPos(price.node, 0, 5);
            const buy = button(card, t('deposit.buy'), w - 40, 46, () => void this.buy(p), 'primary', FontSize.body);
            buy.node.name = `Buy:${p.code}`;
            setPos(buy.node, 0, -48);
        });
    }

    private busy = false;

    private async buy(p: Pack): Promise<void> {
        if (this.busy) return;
        this.busy = true;
        let o: Order;
        try {
            o = await this.ctx.payment.createOrder(p.code);
        } catch (err) {
            this.fail(err);
            return;
        } finally {
            this.busy = false;
        }
        if (!this.alive()) return;
        this.watch?.cancel();
        this.order = o;
        this.showOrder(o);
        void this.loadHistory();
        // A browser opens a new window only from a click, so the player opens
        // the page with the button (a popup after this await would be blocked).
        const watch = new OrderWatch({
            get: (id) => this.ctx.payment.order(id),
            wait: (ms) => new Promise((r) => setTimeout(r, ms)),
            now: () => Date.now(),
        }, (next) => {
            if (!this.alive()) return;
            this.order = { ...next, pay_url: o.pay_url };
            this.showOrder(this.order);
            if (isFinalOrder(next)) void this.loadHistory();
        });
        this.watch = watch;
        void watch.run(o);
    }

    private showOrder(o: Order): void {
        this.status.active = true;
        this.statusLabel.string = t('deposit.order', { id: o.id, status: statusText(o) });
        this.statusLabel.color = o.status === 'credited' ? Colors.success
            : o.status === 'failed' || o.status === 'expired' ? Colors.danger : Colors.text;
        this.openBtn.node.active = o.status === 'pending' && !!o.pay_url;
    }

    private openPayment(): void {
        const url = this.order?.pay_url;
        if (!url) return;
        // noopener: unlike a link, window.open hands the new page window.opener,
        // which a payment page could use to send this tab to a phishing page.
        (globalThis as { open?: (u: string, target: string, features?: string) => unknown }).open?.(url, '_blank', 'noopener,noreferrer');
        this.ctx.views.toast(t('deposit.hint'), 'info', 4);
    }

    private async loadHistory(): Promise<void> {
        let items: Order[];
        try {
            items = (await this.ctx.payment.orders({ page: 1, size: 4 })).items;
        } catch (err) {
            this.fail(err);
            return;
        }
        if (!this.alive()) return;
        this.history.destroyAllChildren();
        const rows: Cell[][] = items.map((o) => [
            dateTime(o.created_at),
            o.id,
            t('deposit.price', { n: o.amount }),
            credits(o.credits),
            { text: statusText(o), color: o.status === 'credited' ? Colors.success : o.status === 'pending' || o.status === 'paid' ? Colors.text : Colors.danger },
        ]);
        table(this.history, [
            { title: t('col.time'), width: 220 },
            { title: t('col.order'), width: 120, align: 'center' },
            { title: t('col.price'), width: 160, align: 'right' },
            { title: t('col.credits'), width: 180, align: 'right' },
            { title: t('col.status'), width: 220, align: 'center' },
        ], rows, 0, 36);
        if (items.length === 0) {
            const empty = label(this.history, t('list.empty'), { size: FontSize.small, color: Colors.textDim, width: 400 });
            setPos(empty.node, 0, -50);
        }
    }
}
