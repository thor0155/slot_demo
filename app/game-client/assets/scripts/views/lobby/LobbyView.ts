import { Color, Graphics, Label, Node } from 'cc';

import { Lobby } from '../../api/gameApi';
import type { AppContext } from '../../core/context';
import { credits } from '../../core/format';
import { errorText, t } from '../../core/i18n';
import { View } from '../../core/ViewManager';
import { errorCode } from '../../net/errors';
import type { SocketState } from '../../net/ws';
import { Colors, DESIGN_H, DESIGN_W, FontSize } from '../../ui/theme';
import { button, drawBox, label, makeNode, panel, setPos } from '../../ui/widgets';

const GAME_CODE = 'cosmic-cascade';

export class LobbyView extends View {
    private balance!: Label;
    private conn!: Label;
    private connDot!: Graphics;
    private notice!: Label;
    private badge!: Label;

    constructor(private readonly ctx: AppContext) {
        super();
    }

    build(root: Node): void {
        this.buildTopBar(root);
        this.notice = label(root, '', { size: FontSize.body, color: Colors.warn, width: 1100 });
        setPos(this.notice.node, 0, DESIGN_H / 2 - 120);

        const heading = label(root, t('lobby.games'), { size: FontSize.heading, bold: true, align: 'left' });
        setPos(heading.node, -DESIGN_W / 2 + 60, DESIGN_H / 2 - 170);
        this.buildGameCard(root);

        this.onDispose(this.ctx.store.subscribe((s) => {
            this.balance.string = credits(s.balance);
            this.showConn(s.conn);
            const fs = this.ctx.store.gameState(GAME_CODE)?.free_spins_left ?? 0;
            this.badge.string = fs > 0 ? t('lobby.freeSpins', { n: fs }) : '';
            this.badge.node.parent!.active = fs > 0;
        }));
        void this.refresh();
    }

    private buildTopBar(root: Node): void {
        const bar = makeNode('TopBar', root, DESIGN_W, 84);
        drawBox(bar, Colors.panel, 0);
        setPos(bar, 0, DESIGN_H / 2 - 42);
        const left = -DESIGN_W / 2 + 40;

        const nick = this.ctx.session.user?.nickname ?? '';
        const shown = nick.length > 18 ? `${nick.slice(0, 17)}…` : nick;
        const name = label(bar, shown, { size: FontSize.heading, bold: true, align: 'left' });
        setPos(name.node, left, 12);
        const dotNode = makeNode('ConnDot', bar, 12, 12);
        setPos(dotNode, left + 6, -18);
        this.connDot = dotNode.addComponent(Graphics);
        this.conn = label(bar, '', { size: FontSize.small, color: Colors.textDim, align: 'left', width: 200 });
        setPos(this.conn.node, left + 20, -18);

        const balLabel = label(bar, t('lobby.balance'), { size: FontSize.small, color: Colors.textDim, align: 'right', width: 200 });
        setPos(balLabel.node, -40, 16);
        this.balance = label(bar, '', { size: 30, bold: true, color: Colors.gold, align: 'right' });
        setPos(this.balance.node, -40, -14);

        const actions: [string, () => void, 'primary' | 'secondary'][] = [
            [t('lobby.deposit'), () => this.ctx.views.toast(t('common.comingSoon')), 'primary'],
            [t('lobby.member'), () => this.ctx.views.toast(t('common.comingSoon')), 'secondary'],
            [t('lobby.logout'), () => this.ctx.nav.logout(), 'secondary'],
            [t('lang.switch'), () => this.ctx.nav.toggleLang(), 'secondary'],
        ];
        const widths = [120, 150, 120, 80];
        // right-aligned: the last button ends 30px from the right edge
        let x = DESIGN_W / 2 - 30 - widths.reduce((a, b) => a + b, 0) - 12 * (widths.length - 1);
        actions.forEach(([text, fn, style], i) => {
            const b = button(bar, text, widths[i], 48, fn, style, FontSize.small);
            setPos(b.node, x + widths[i] / 2, 0);
            x += widths[i] + 12;
        });
    }

    private buildGameCard(root: Node): void {
        const card = panel(root, 380, 340);
        setPos(card, -DESIGN_W / 2 + 60 + 190, -40);

        // Cover art drawn in code: a planet with a ring and a few stars.
        const art = makeNode('Art', card, 340, 190);
        setPos(art, 0, 55);
        const g = art.addComponent(Graphics);
        g.fillColor = new Color(32, 22, 72);
        g.roundRect(-170, -95, 340, 190, 14);
        g.fill();
        g.fillColor = new Color(123, 92, 255);
        g.circle(-20, 0, 52);
        g.fill();
        g.lineWidth = 6;
        g.strokeColor = new Color(255, 212, 107);
        g.ellipse(-20, 0, 92, 22);
        g.stroke();
        g.fillColor = Colors.gold;
        for (const [sx, sy, r] of [[110, 55, 5], [130, 10, 3], [80, -60, 4], [-140, 60, 3], [-120, -55, 5]]) {
            g.circle(sx, sy, r);
            g.fill();
        }

        const title = label(card, 'Cosmic Cascade', { size: FontSize.heading, bold: true, width: 340 });
        setPos(title.node, 0, -66);
        const play = button(card, t('lobby.play'), 300, 56, () => this.ctx.views.toast(t('common.comingSoon')));
        setPos(play.node, 0, -130);

        const badgeBox = makeNode('Badge', card, 220, 34);
        drawBox(badgeBox, Colors.success, 17);
        setPos(badgeBox, 60, 150);
        this.badge = label(badgeBox, '', { size: FontSize.small, bold: true, color: Colors.bg, width: 210 });
        badgeBox.active = false;
    }

    private showConn(s: SocketState): void {
        const key = s === 'open' ? 'conn.open' : s === 'connecting' ? 'conn.connecting'
            : s === 'reconnecting' ? 'conn.reconnecting' : 'conn.offline';
        this.conn.string = t(key);
        const c = s === 'open' ? Colors.success : s === 'connecting' || s === 'reconnecting' ? Colors.warn : Colors.danger;
        this.connDot.clear();
        this.connDot.fillColor = c;
        this.connDot.circle(0, 0, 6);
        this.connDot.fill();
    }

    private async refresh(): Promise<void> {
        let lobby: Lobby;
        try {
            lobby = await this.ctx.game.lobby();
        } catch (err) {
            if (this.root.isValid) this.ctx.views.toast(errorText(errorCode(err)), 'error');
            return;
        }
        if (!this.root.isValid) return;
        this.ctx.store.set({ balance: lobby.balance, gamesState: lobby.games_state ?? [], maintenance: lobby.maintenance });
        const parts = [...lobby.announcements];
        if (lobby.maintenance) parts.unshift(t('lobby.maintenance'));
        this.notice.string = parts.join('   ·   ');
        this.notice.color = lobby.maintenance ? Colors.warn : Colors.textDim;
    }
}
