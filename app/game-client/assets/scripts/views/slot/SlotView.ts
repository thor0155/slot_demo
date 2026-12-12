// The slot screen of Cosmic Cascade: grid, win meter, bet, spin / auto /
// turbo, free spins and the paytable. SlotController decides the flow; this
// view lays it out and plays results back.
import { Label, Node, tween, UIOpacity, UITransform } from 'cc';

import type { GameDetail } from '../../api/gameApi';
import type { AppContext } from '../../core/context';
import { credits, newReqId } from '../../core/format';
import { errorText, t } from '../../core/i18n';
import { View } from '../../core/ViewManager';
import { errorCode } from '../../net/errors';
import type { SpinResult } from '../../net/protocol/messages';
import { CELLS, playback, Step } from '../../slot/grid';
import { AUTO_COUNTS, Banner, SlotController, Snapshot } from '../../slot/SlotController';
import { Colors, DESIGN_H, DESIGN_W, FontSize } from '../../ui/theme';
import { blocker, button, drawBox, label, makeNode, panel, setPos, UIButton } from '../../ui/widgets';
import { GridView } from './GridView';
import { HistoryPanel } from './HistoryPanel';
import { SYMBOL_NAMES, symbolNode } from './symbols';

export const GAME_CODE = 'cosmic-cascade';
const COL_X = 345; // centre of the control column

/** A grid to show before the first spin: every symbol, no win. */
const IDLE_GRID = Array.from({ length: CELLS }, (_, i) => 1 + ((i * 7) % 9));

export class SlotView extends View {
    private ctrl!: SlotController;
    private grid!: GridView;
    private detail: GameDetail | null = null;

    private balance!: Label;
    private conn!: Label;
    private win!: Label;
    private message!: Label;
    private betLabel!: Label;
    private back!: UIButton;
    private langBtn!: UIButton;
    private paytable!: UIButton;
    private history!: UIButton;
    private minus!: UIButton;
    private plus!: UIButton;
    private spinBtn!: UIButton;
    private autoBtns: UIButton[] = [];
    private turbo!: UIButton;
    private freePanel!: Node;
    private freeLeft!: Label;
    private freeMult!: Label;
    private freeWin!: Label;
    private last: Snapshot | null = null;

    constructor(private readonly ctx: AppContext) {
        super();
    }

    build(root: Node): void {
        this.buildTopBar(root);
        this.grid = new GridView(root, 98, 6);
        setPos(this.grid.node, -300, -36);
        this.grid.set(IDLE_GRID);
        this.buildControls(root);

        this.ctrl = new SlotController({
            gameCode: GAME_CODE,
            store: this.ctx.store,
            spin: (reqId, code, bet) => this.ctx.socket.spin(reqId, code, bet),
            presenter: {
                render: (s) => this.render(s),
                play: (r, turbo) => this.play(r, turbo),
                banner: (b) => this.banner(b),
                error: (code) => this.ctx.views.toast(errorText(code), 'error'),
            },
            newReqId,
            wait: (ms) => new Promise((r) => setTimeout(r, ms)),
        });
        this.onDispose(() => this.ctrl.dispose());
        this.onDispose(this.ctx.store.subscribe((s) => {
            this.conn.string = s.conn === 'open' ? '' : t(s.conn === 'reconnecting' || s.conn === 'connecting' ? 'conn.reconnecting' : 'conn.offline');
        }));
        this.setControlsEnabled(false);
        this.message.string = t('slot.loading');
        void this.load();
    }

    private async load(): Promise<void> {
        let d: GameDetail;
        try {
            d = await this.ctx.game.gameDetail(GAME_CODE);
        } catch (err) {
            if (this.root.isValid) this.ctx.views.toast(errorText(errorCode(err)), 'error');
            return;
        }
        if (!this.root.isValid) return;
        this.detail = d;
        this.message.string = '';
        this.ctrl.init(d.bets, d.bets[0]);
    }

    // ---- layout ----

    private buildTopBar(root: Node): void {
        const bar = makeNode('TopBar', root, DESIGN_W, 72);
        drawBox(bar, Colors.panel, 0);
        setPos(bar, 0, DESIGN_H / 2 - 36);
        this.back = button(bar, `‹ ${t('slot.close')}`, 130, 46, () => this.ctx.nav.exit(), 'secondary', FontSize.small);
        setPos(this.back.node, -DESIGN_W / 2 + 95, 0);
        const title = label(bar, 'Cosmic Cascade', { size: FontSize.heading, bold: true, align: 'left' });
        setPos(title.node, -DESIGN_W / 2 + 185, 0);
        this.conn = label(bar, '', { size: FontSize.small, color: Colors.warn, align: 'left', width: 200 });
        setPos(this.conn.node, -DESIGN_W / 2 + 430, 0);

        const balLabel = label(bar, t('slot.balance'), { size: FontSize.small, color: Colors.textDim, align: 'right', width: 200 });
        setPos(balLabel.node, 60, 14);
        this.balance = label(bar, '', { size: 28, bold: true, color: Colors.gold, align: 'right' });
        setPos(this.balance.node, 60, -13);
        this.history = button(bar, t('slot.history'), 130, 46, () => new HistoryPanel(this.ctx, this.root), 'secondary', FontSize.small);
        setPos(this.history.node, DESIGN_W / 2 - 390, 0);
        this.paytable = button(bar, t('slot.paytable'), 130, 46, () => this.showPaytable(), 'secondary', FontSize.small);
        setPos(this.paytable.node, DESIGN_W / 2 - 250, 0);
        const lang = button(bar, t('lang.switch'), 80, 46, () => this.ctx.nav.toggleLang(), 'secondary', FontSize.small);
        setPos(lang.node, DESIGN_W / 2 - 130, 0);
        // switching language rebuilds the view, so it is locked like Back during spins
        this.langBtn = lang;
    }

    private buildControls(root: Node): void {
        // free spins panel (top of the column)
        this.freePanel = panel(root, 400, 130, Colors.secondary);
        setPos(this.freePanel, COL_X, 195);
        const ft = label(this.freePanel, t('slot.free'), { size: FontSize.body, bold: true, color: Colors.gold, width: 380 });
        setPos(ft.node, 0, 40);
        this.freeLeft = label(this.freePanel, '', { size: FontSize.body, width: 380 });
        setPos(this.freeLeft.node, 0, 10);
        this.freeMult = label(this.freePanel, '', { size: FontSize.body, width: 380 });
        setPos(this.freeMult.node, 0, -18);
        this.freeWin = label(this.freePanel, '', { size: FontSize.body, width: 380 });
        setPos(this.freeWin.node, 0, -46);
        this.freePanel.active = false;

        const winTitle = label(root, t('slot.win'), { size: FontSize.small, color: Colors.textDim, width: 400 });
        setPos(winTitle.node, COL_X, 105);
        this.win = label(root, credits(0), { size: 40, bold: true, color: Colors.gold }); // no width: a bold label's box would show
        setPos(this.win.node, COL_X, 70);
        this.message = label(root, '', { size: FontSize.body, color: Colors.text, width: 400 });
        setPos(this.message.node, COL_X, 28);

        const betTitle = label(root, t('slot.bet'), { size: FontSize.small, color: Colors.textDim, width: 400 });
        setPos(betTitle.node, COL_X, -18);
        this.minus = button(root, '−', 64, 54, () => this.ctrl.changeBet(-1), 'secondary', FontSize.heading);
        setPos(this.minus.node, COL_X - 140, -60);
        this.plus = button(root, '+', 64, 54, () => this.ctrl.changeBet(+1), 'secondary', FontSize.heading);
        setPos(this.plus.node, COL_X + 140, -60);
        this.betLabel = label(root, '', { size: 30, bold: true });
        setPos(this.betLabel.node, COL_X, -60);

        this.spinBtn = button(root, t('slot.spin'), 340, 76, () => this.onSpin(), 'primary', 30);
        setPos(this.spinBtn.node, COL_X, -150);

        AUTO_COUNTS.forEach((n, i) => {
            const b = button(root, t('slot.auto', { n }), 104, 48, () => this.ctrl.startAuto(n), 'secondary', FontSize.small);
            setPos(b.node, COL_X + (i - 1) * 118, -232);
            this.autoBtns.push(b);
        });
        this.turbo = button(root, t('slot.turboOff'), 200, 44, () => this.ctrl.toggleTurbo(), 'secondary', FontSize.small);
        setPos(this.turbo.node, COL_X, -300);
    }

    private onSpin(): void {
        const s = this.last;
        if (s && s.auto > 0) this.ctrl.stopAuto();
        else this.ctrl.spin();
    }

    private setControlsEnabled(on: boolean): void {
        for (const b of [this.minus, this.plus, this.spinBtn, ...this.autoBtns, this.turbo, this.paytable]) b.setEnabled(on);
    }

    private render(s: Snapshot): void {
        if (!this.root.isValid) return;
        this.last = s;
        this.balance.string = credits(s.balance);
        const free = s.free;
        this.betLabel.string = credits(free ? free.bet : s.bet);
        const i = s.bets.indexOf(s.bet);
        this.minus.setEnabled(!s.locked && !free && i > 0);
        this.plus.setEnabled(!s.locked && !free && i < s.bets.length - 1);
        for (const b of this.autoBtns) b.setEnabled(!s.locked && !free);
        this.back.setEnabled(!s.locked);
        this.history.setEnabled(!s.locked);
        this.langBtn.setEnabled(!s.locked);
        this.paytable.setEnabled(this.detail !== null);
        this.turbo.setEnabled(true);
        this.turbo.setText(t(s.turbo ? 'slot.turboOn' : 'slot.turboOff'));
        if (s.auto > 0) {
            this.spinBtn.setText(t('slot.stop', { n: s.auto }));
            this.spinBtn.setEnabled(true);
        } else {
            this.spinBtn.setText(t(free ? 'slot.freeSpin' : 'slot.spin'));
            this.spinBtn.setEnabled(!s.locked && s.bets.length > 0);
        }
        if (!s.busy) this.win.string = credits(s.lastWin);
        this.freePanel.active = !!free;
        if (free) {
            this.freeLeft.string = t('slot.freeLeft', { n: free.left });
            this.freeMult.string = t('slot.freeMult', { n: free.multiplier });
            this.freeWin.string = t('slot.freeWin', { amount: credits(free.totalWin) });
        }
    }

    // ---- playback ----

    private async play(r: SpinResult, turbo: boolean): Promise<void> {
        this.grid.speed = turbo ? 0.4 : 1;
        this.win.string = credits(0);
        this.message.string = '';
        let removed: number[] = [];
        for (const step of playback(r)) {
            if (!this.root.isValid) return;
            await this.playStep(step, removed);
            if (step.kind === 'win') removed = step.positions;
        }
        if (!this.root.isValid) return;
        this.win.string = credits(r.total_win);
        if (r.max_win) this.message.string = t('slot.maxWin');
    }

    private async playStep(step: Step, removed: number[]): Promise<void> {
        switch (step.kind) {
            case 'grid':
                await this.grid.drop(step.grid);
                break;
            case 'win':
                this.message.string = `+${credits(step.amount)}`;
                this.win.string = credits(step.total);
                await this.grid.highlight(step.positions);
                break;
            case 'tumble':
                await this.grid.tumble(step.tumble, step.grid, removed);
                break;
            case 'multiplier':
                this.message.string = t('slot.multiplier', { n: step.multiplier });
                await this.grid.pulse(step.orbs);
                this.win.string = credits(step.win);
                break;
            case 'scatter':
                this.message.string = t('slot.scatter', { amount: credits(step.amount) });
                await this.grid.pulse(step.positions);
                break;
        }
    }

    /** A message over the grid that dismisses itself. */
    private banner(b: Banner): Promise<void> {
        const text = b.kind === 'freeStart' ? t('slot.freeStart', { n: b.spins })
            : b.kind === 'freeMore' ? t('slot.freeMore', { n: b.spins })
                : b.kind === 'freeResume' ? t('slot.freeResume', { n: b.spins })
                    : t('slot.freeEnd', { amount: credits(b.win) });
        const n = makeNode('Banner', this.root, 560, 140);
        drawBox(n, Colors.panel, 20, Colors.gold, 4);
        setPos(n, -300, -36);
        label(n, text, { size: 34, bold: true, color: Colors.gold, width: 520 });
        const op = n.addComponent(UIOpacity);
        const hold = this.last?.turbo ? 0.9 : 1.8;
        return new Promise((done) => {
            tween(op).delay(hold).to(0.25, { opacity: 0 }).call(() => {
                if (n.isValid) n.destroy();
                done();
            }).start();
        });
    }

    // ---- paytable ----

    private showPaytable(): void {
        const d = this.detail;
        if (!d) return;
        const bet = this.last?.free?.bet ?? this.last?.bet ?? d.bets[0];
        const layer = makeNode('Paytable', this.root, DESIGN_W, DESIGN_H);
        blocker(layer, DESIGN_W, DESIGN_H);
        const box = panel(layer, 1040, 640);
        const title = label(box, t('pay.title'), { size: FontSize.heading, bold: true, width: 600 });
        setPos(title.node, 0, 280);
        const sub = label(box, t('pay.forBet', { bet: credits(bet) }), { size: FontSize.small, color: Colors.textDim, width: 600 });
        setPos(sub.node, 0, 246);

        const m = d.min_count;
        const heads = [t('pay.symbol'), `${m}–${m + 1}`, `${m + 2}–${m + 3}`, `${m + 4}+`];
        const cols = [-400, -230, -120, -10];
        heads.forEach((h, i) => {
            const l = label(box, h, { size: FontSize.small, color: Colors.textDim, width: 120 });
            setPos(l.node, cols[i], 205);
        });
        const paying = d.symbols.filter((s) => s.pays && s.pays.length === 3).reverse(); // highest first
        paying.forEach((s, row) => {
            const y = 165 - row * 46;
            const icon = symbolNode(box, s.id, 42);
            setPos(icon, cols[0] - 40, y);
            const name = label(box, SYMBOL_NAMES[s.id] ?? s.name, { size: FontSize.small, align: 'left', width: 100 });
            setPos(name.node, cols[0] - 12, y);
            s.pays!.forEach((p, i) => {
                const l = label(box, credits(Math.floor((bet * p) / 100)), { size: FontSize.small, width: 110 });
                setPos(l.node, cols[i + 1], y);
            });
        });

        const pays = Object.keys(d.scatter_pays).map(Number).sort((a, b) => a - b);
        const payText = pays.map((k, i) => `${k}${i === pays.length - 1 ? '+' : ''} → ×${d.scatter_pays[String(k)]}`).join(', ');
        const rules = [
            t('pay.rules1', { n: m }),
            t('pay.rules2'),
            t('pay.rules3', { pays: payText, n: d.free_spins, m: d.retrigger_spins }),
            t('pay.rules4', { x: d.max_win_x, rtp: (d.rtp * 100).toFixed(0) }),
        ];
        let y = 190;
        for (const r of rules) {
            const l = label(box, r, { size: FontSize.small, color: Colors.text, width: 430, wrap: true, align: 'left' });
            const tr = l.node.getComponent(UITransform)!;
            tr.setAnchorPoint(0, 1); // laid out from the top
            l.node.setPosition(70, y, 0);
            l.updateRenderData(true);
            y -= tr.height + 18;
        }
        const close = button(box, t('common.ok'), 200, 52, () => layer.destroy());
        setPos(close.node, 0, -280);
    }
}
