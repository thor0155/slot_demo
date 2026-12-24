// The slot screen of Cosmic Cascade: grid, win meter, bet, spin / auto /
// turbo, free spins, the rules, the intro and the first-time hints. SlotController decides the flow; this
// view lays it out and plays results back.
import { Label, Node, tween, UIOpacity } from 'cc';

import type { GameDetail } from '../../api/gameApi';
import type { AppContext } from '../../core/context';
import { credits, newReqId } from '../../core/format';
import { errorText, t } from '../../core/i18n';
import { View } from '../../core/ViewManager';
import { errorCode } from '../../net/errors';
import type { SpinResult } from '../../net/protocol/messages';
import { CELLS, playback, Step } from '../../slot/grid';
import { Hint, hintText, Hints, introCards } from '../../slot/hints';
import { AUTO_COUNTS, Banner, SlotController, Snapshot } from '../../slot/SlotController';
import { Colors, DESIGN_H, DESIGN_W, FontSize } from '../../ui/theme';
import { button, drawBox, label, makeNode, panel, setPos, UIButton } from '../../ui/widgets';
import { GridView } from './GridView';
import { HistoryPanel } from './HistoryPanel';
import { IntroPanel } from './IntroPanel';
import { RulesPanel } from './RulesPanel';

const COL_X = 345; // centre of the control column

/** The panels a hint must not cover (their layers' names). */
const PANELS = new Set(['Intro', 'Rules', 'History']);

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
    private rules!: UIButton;
    private history!: UIButton;
    private demoBadge!: Node;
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
    private hints!: Hints;
    private hintNode: Node | null = null;
    private hintQueue: Hint[] = [];

    constructor(private readonly ctx: AppContext) {
        super();
    }

    build(root: Node): void {
        this.hints = new Hints(this.ctx.session.gameCode);
        this.buildTopBar(root);
        this.grid = new GridView(root, 98, 6);
        setPos(this.grid.node, -300, -36);
        this.grid.set(IDLE_GRID);
        this.buildControls(root);

        this.ctrl = new SlotController({
            gameCode: this.ctx.session.gameCode,
            store: this.ctx.store,
            spin: (reqId, code, bet) => this.ctx.socket.spin(reqId, code, bet),
            presenter: {
                render: (s) => this.render(s),
                play: (r, turbo) => this.play(r, turbo),
                banner: (b) => this.banner(b),
                error: (code) => this.onError(code),
            },
            newReqId,
            wait: (ms) => new Promise((r) => setTimeout(r, ms)),
        });
        this.onDispose(() => this.ctrl.dispose());
        this.onDispose(this.ctx.store.subscribe((s) => {
            // demo play (known from Welcome): a badge, and no bet history to show
            this.demoBadge.active = s.demo;
            this.history.node.active = !s.demo;
            this.conn.string = s.conn === 'open' ? '' : t(s.conn === 'reconnecting' || s.conn === 'connecting' ? 'conn.reconnecting' : 'conn.offline');
            // beside the intro, before the game starts (render() keeps it after); blank until connected
            if (!this.last && s.conn === 'open') this.balance.string = credits(s.balance);
        }));
        this.setControlsEnabled(false);
        this.message.string = t('slot.loading');
        void this.load();
    }

    /**
     * Loads the game's rules and waits for the first connection (at most
     * config.loading.connectWaitMs) under the loading screen, then lifts it on the intro or
     * on a slot ready to play.
     */
    private async load(): Promise<void> {
        const { views, store } = this.ctx;
        const connected = store.when((s) => s.conn === 'open', this.ctx.config.loading.connectWaitMs);
        let d: GameDetail;
        try {
            d = await this.ctx.game.gameDetail(this.ctx.session.gameCode);
        } catch (err) {
            if (this.root.isValid) {
                views.uncover();
                views.toast(errorText(errorCode(err)), 'error');
            }
            return;
        }
        await connected;
        if (!this.root.isValid) return;
        this.detail = d;
        this.message.string = '';
        if (!this.hints.takeIntro()) {
            this.ctrl.init(d.bets, d.bets[0]);
        } else {
            // the game starts (and resumes free spins) once the intro is closed
            new IntroPanel(this.root, introCards(d), (hide) => {
                if (hide) this.hints.hideIntro();
                if (this.root.isValid) this.ctrl.init(d.bets, d.bets[0]);
            });
        }
        views.uncover();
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
        this.demoBadge = makeNode('Demo', bar, 84, 32);
        drawBox(this.demoBadge, Colors.gold, 16);
        label(this.demoBadge, t('demo.badge'), { size: FontSize.small, bold: true, color: Colors.bg });
        setPos(this.demoBadge, -DESIGN_W / 2 + 445, 0);
        this.demoBadge.active = false;
        this.conn = label(bar, '', { size: FontSize.small, color: Colors.warn, align: 'left', width: 200 });
        setPos(this.conn.node, -DESIGN_W / 2 + 500, 0);

        const balLabel = label(bar, t('slot.balance'), { size: FontSize.small, color: Colors.textDim, align: 'right', width: 200 });
        setPos(balLabel.node, 60, 14);
        this.balance = label(bar, '', { size: 28, bold: true, color: Colors.gold, align: 'right' });
        setPos(this.balance.node, 60, -13);
        this.history = button(bar, t('slot.history'), 130, 46, () => new HistoryPanel(this.ctx, this.root), 'secondary', FontSize.small);
        setPos(this.history.node, DESIGN_W / 2 - 390, 0);
        this.rules = button(bar, t('slot.rules'), 130, 46, () => this.showRules(), 'secondary', FontSize.small);
        setPos(this.rules.node, DESIGN_W / 2 - 250, 0);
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
        for (const b of [this.minus, this.plus, this.spinBtn, ...this.autoBtns, this.turbo, this.rules]) b.setEnabled(on);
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
        this.rules.setEnabled(this.detail !== null);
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
                this.hintOnce('multiplier');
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
                if (b.kind === 'freeStart' || b.kind === 'freeResume') this.hintOnce('freeSpins');
                done();
            }).start();
        });
    }

    /**
     * The first time a feature happens, a short hint at the top of the grid.
     * It does not hold up play, and fades by itself. One showing makes the
     * next wait for it; with a panel open it is not shown (nor counted as
     * seen), so it comes the next time the feature happens.
     */
    private hintOnce(h: Hint): void {
        if (!this.root.isValid || this.root.children.some((c) => PANELS.has(c.name))) return;
        if (this.hintNode?.isValid) {
            if (!this.hintQueue.includes(h)) this.hintQueue.push(h);
            return;
        }
        if (!this.hints.first(h)) {
            const next = this.hintQueue.shift(); // already seen: the next waiting one, if any
            if (next) this.hintOnce(next);
            return;
        }
        const n = makeNode('Hint', this.root, 580, 96);
        drawBox(n, Colors.secondary, 14, Colors.gold, 2);
        setPos(n, -300, 160);
        label(n, hintText(h), { size: FontSize.small, color: Colors.text, width: 540, wrap: true });
        this.hintNode = n;
        const op = n.addComponent(UIOpacity);
        tween(op).delay(this.last?.turbo ? 3 : 5).to(0.4, { opacity: 0 }).call(() => {
            if (n.isValid) n.destroy();
            this.hintNode = null;
            const next = this.hintQueue.shift();
            if (next) this.hintOnce(next);
        }).start();
    }

    /**
     * A spin's error. Out of demo credits (less than the smallest bet: the
     * server refills only then), demo play offers them back; short of the
     * bet chosen, a lower one still plays, and the error says so.
     */
    private onError(code: string): void {
        const s = this.ctx.store.state;
        const min = this.detail?.bets[0] ?? 0;
        if (code === 'InsufficientBalance' && s.demo && s.balance < min) {
            this.ctx.views.dialog(t('demo.outTitle'), t('demo.outText'), [
                { text: t('launch.close'), style: 'secondary', onClick: () => this.ctx.nav.exit() },
                { text: t('demo.refill'), onClick: () => this.ctx.socket.demoRefill() },
            ]);
            return;
        }
        this.ctx.views.toast(errorText(code), 'error');
    }

    /** The rules pages, at the bet being played (a free spin's is the one that triggered it). */
    private showRules(): void {
        const d = this.detail;
        if (!d) return;
        new RulesPanel(this.root, d, this.last?.free?.bet ?? this.last?.bet ?? d.bets[0]);
    }
}
