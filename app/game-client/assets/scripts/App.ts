// Entry component, attached to the Canvas of Main.scene: builds the services,
// wires the game socket to the store and opens the slot.
//
// The client is the game only (docs/11-platform-web.md): the platform site
// opens it, usually in an iframe, with ?launch=<one-time token>&lang=…. The
// client trades the token for a game session and talks to game alone. Sign-in,
// wallet, top-ups and the lobby are the platform site's.
import { _decorator, Component, ResolutionPolicy, view } from 'cc';
import { DEBUG } from 'cc/env';

import { GameApi } from './api/gameApi';
import { CLIENT_VERSION, loadConfig } from './config';
import type { AppContext, Nav } from './core/context';
import { credits } from './core/format';
import { currentLang, errorText, setLang, t } from './core/i18n';
import { Store } from './core/Store';
import { ViewManager } from './core/ViewManager';
import { HttpClient } from './net/http';
import { readLaunch, stripLaunch } from './net/launch';
import type { KickReason } from './net/protocol/messages';
import { Session } from './net/session';
import { GameSocket } from './net/ws';
import { DESIGN_H, DESIGN_W } from './ui/theme';
import { loadingScreen } from './views/slot/LoadingScreen';
import { SlotView } from './views/slot/SlotView';

const { ccclass } = _decorator;

/** The message that asks the platform page to close the game. */
export const CLOSE_MESSAGE = { type: 'close' } as const;

@ccclass('App')
export class App extends Component {
    private ctx!: AppContext;

    onLoad(): void {
        view.setDesignResolutionSize(DESIGN_W, DESIGN_H, ResolutionPolicy.SHOW_ALL);

        const config = loadConfig();
        const launch = readLaunch(globalThis.location?.search ?? '');
        if (launch) {
            // the token works once: keep it out of reloads, history and copied links
            globalThis.history?.replaceState(null, '', stripLaunch(globalThis.location.href));
            if (launch.lang) setLang(launch.lang);
        }
        const session = new Session(globalThis.sessionStorage);
        const game = new GameApi(new HttpClient(config.gameUrl, session));
        const socket = new GameSocket({ url: config.wsUrl, session, clientVersion: CLIENT_VERSION });
        const store = new Store();
        const views = new ViewManager(this.node);
        // the game's logo until the slot is ready (SlotView lifts it)
        views.cover(loadingScreen, config.loading);

        const ctx: AppContext = { config, session, game, socket, store, views, nav: null! };
        ctx.nav = this.makeNav(ctx);
        this.ctx = ctx;

        socket.onState = (s) => store.set({ conn: s });
        socket.onWelcome = (w) => store.set({ balance: w.balance, gamesState: w.games_state ?? [], demo: w.demo === true });
        socket.onBalance = (b) => {
            store.set({ balance: b.balance });
            if (b.reason === 'payout') return; // a spin's win paid late: the spin already showed it
            const key = b.reason === 'deposit' ? 'balance.deposit' : b.reason === 'bet_rollback' ? 'balance.refund'
                : b.reason === 'demo_refill' ? 'demo.refilled' : 'balance.admin';
            views.toast(t(key, { amount: credits(b.balance) }), 'success', 4);
        };
        socket.onKicked = (reason) => this.onKicked(reason);
        socket.onAuthLost = () => session.clear();
        socket.onError = (code) => views.toast(errorText(code), 'error');
        session.onEnded = () => {
            socket.stop();
            this.ended('launch.ended');
        };

        if (DEBUG || /[?&]uitest=1\b/.test(globalThis.location?.search ?? '')) {
            // UI smoke tests (tests/ui) drive the client through this handle.
            // It exposes nothing a player could not reach with dev tools anyway.
            (globalThis as { slotDemo?: AppContext }).slotDemo = ctx;
        }

        if (launch) {
            void this.launch(launch.token);
        } else if (session.active) {
            // a reload of a launched tab: the session is still in sessionStorage
            this.open();
        } else {
            this.ended('launch.ended');
        }
    }

    /** Trades the launch token for a game session and opens the slot. */
    private async launch(token: string): Promise<void> {
        try {
            const s = await this.ctx.game.startSession(token);
            this.ctx.session.start(s.token, s.game_code);
        } catch {
            this.ended('launch.failed');
            return;
        }
        this.open();
    }

    private open(): void {
        this.ctx.socket.start();
        this.ctx.views.show(() => new SlotView(this.ctx));
    }

    /** Says the game cannot go on; its only button leaves. */
    private ended(message: 'launch.ended' | 'launch.failed'): void {
        this.ctx.views.dialog(t('launch.title'), t(message), [{ text: t('launch.close'), onClick: () => this.ctx.nav.exit() }]);
    }

    /**
     * Leaves the game: tells the page that embeds it, which closes the iframe
     * and refreshes the balance. The message carries nothing secret, and the
     * platform site only takes it from its own iframe. Opened on its own (a
     * phone opening the launch URL full page), the client tries to close the
     * tab and says so when the browser does not allow it.
     */
    private exit(): void {
        this.ctx.socket.stop();
        const w = globalThis as unknown as Window;
        if (w.parent !== w) {
            w.parent.postMessage(CLOSE_MESSAGE, '*');
            return;
        }
        w.close();
        setTimeout(() => this.ctx.views.toast(t('launch.closeTab'), 'info', 5), 300);
    }

    onDestroy(): void {
        this.ctx?.socket.stop();
    }

    private makeNav(ctx: AppContext): Nav {
        return {
            exit: () => this.exit(),
            toggleLang: () => {
                setLang(currentLang() === 'en' ? 'zh-TW' : 'en');
                ctx.views.reload();
            },
        };
    }

    private onKicked(reason: KickReason): void {
        const { views, socket, nav } = this.ctx;
        const message = t(`kick.${reason}` as Parameters<typeof t>[0]);
        if (reason === 'banned') {
            this.ctx.session.clear();
            views.toast(message, 'error', 5);
            return;
        }
        views.dialog(t('kick.title'), message, [
            { text: t('launch.close'), style: 'secondary', onClick: () => nav.exit() },
            { text: reason === 'duplicate_login' ? t('kick.playHere') : t('kick.reconnect'), onClick: () => socket.start() },
        ]);
    }
}
