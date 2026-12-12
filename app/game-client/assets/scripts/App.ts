// Entry component, attached to the Canvas of Main.scene: builds the services,
// wires the game socket to the store and routes to the first view.
import { _decorator, Component, ResolutionPolicy, view } from 'cc';
import { DEBUG } from 'cc/env';

import { AuthApi } from './api/authApi';
import { GameApi } from './api/gameApi';
import { PaymentApi } from './api/paymentApi';
import { PlatformApi } from './api/platformApi';
import { CLIENT_VERSION, loadConfig } from './config';
import type { AppContext, Nav } from './core/context';
import { credits } from './core/format';
import { currentLang, setLang, t } from './core/i18n';
import { Store } from './core/Store';
import { ViewManager } from './core/ViewManager';
import { HttpClient } from './net/http';
import type { KickReason } from './net/protocol/messages';
import { readLaunch, stripLaunch } from './net/launch';
import { GAME_KEY, Session } from './net/session';
import { GameSocket } from './net/ws';
import { DESIGN_H, DESIGN_W } from './ui/theme';
import { ForgotPasswordView } from './views/auth/ForgotPasswordView';
import { LoginView } from './views/auth/LoginView';
import { MfaView } from './views/auth/MfaView';
import { RegisterView } from './views/auth/RegisterView';
import { VerifyEmailView } from './views/auth/VerifyEmailView';
import { LobbyView } from './views/lobby/LobbyView';
import { MemberView } from './views/member/MemberView';
import { SlotView } from './views/slot/SlotView';

const { ccclass } = _decorator;

@ccclass('App')
export class App extends Component {
    private ctx!: AppContext;
    private loggingOut = false;
    /**
     * Opened by a platform launch (docs/11-platform-web.md): the client holds a
     * game session, shows the slot only, and leaves by closing instead of
     * going to the lobby. The sign-in path stays until phase 4.6.3.
     */
    private launched = false;

    onLoad(): void {
        view.setDesignResolutionSize(DESIGN_W, DESIGN_H, ResolutionPolicy.SHOW_ALL);

        const config = loadConfig();
        const launch = readLaunch(globalThis.location?.search ?? '');
        if (launch) {
            // the token works once: keep it out of reloads, history and copied links
            globalThis.history?.replaceState(null, '', stripLaunch(globalThis.location.href));
            if (launch.lang) setLang(launch.lang);
        }
        const gameStore = globalThis.sessionStorage;
        this.launched = launch !== null || !!gameStore?.getItem(GAME_KEY);
        const session = this.launched ? new Session(gameStore, GAME_KEY) : new Session(globalThis.localStorage);
        const auth = new AuthApi(new HttpClient(config.authUrl, session));
        session.setRefresher((rt) => auth.refresh(rt));
        const game = new GameApi(new HttpClient(config.gameUrl, session));
        const payment = new PaymentApi(new HttpClient(config.paymentUrl, session));
        const platform = new PlatformApi(new HttpClient(config.platformUrl, session));
        const socket = new GameSocket({ url: config.wsUrl, session, clientVersion: CLIENT_VERSION });
        const store = new Store();
        const views = new ViewManager(this.node);

        const ctx: AppContext = { config, session, auth, game, payment, platform, socket, store, views, nav: null! };
        ctx.nav = this.makeNav(ctx);
        this.ctx = ctx;

        socket.onState = (s) => store.set({ conn: s });
        socket.onWelcome = (w) => store.set({ balance: w.balance, gamesState: w.games_state ?? [] });
        socket.onBalance = (b) => {
            store.set({ balance: b.balance });
            if (b.reason === 'payout') return; // a spin's win paid late: the spin already showed it
            const key = b.reason === 'deposit' ? 'balance.deposit' : b.reason === 'bet_rollback' ? 'balance.refund' : 'balance.admin';
            views.toast(t(key, { amount: credits(b.balance) }), 'success', 4);
        };
        socket.onKicked = (reason) => this.onKicked(reason);
        socket.onAuthLost = () => session.clear();
        session.onEnded = () => {
            socket.stop();
            if (this.launched) {
                views.dialog(t('launch.title'), t('launch.ended'), [{ text: t('launch.close'), onClick: () => this.exit() }]);
                return;
            }
            views.show(() => new LoginView(ctx));
            if (!this.loggingOut) views.toast(t('session.expired'), 'error', 4);
            this.loggingOut = false;
        };

        if (DEBUG || /[?&]uitest=1\b/.test(globalThis.location?.search ?? '')) {
            // UI smoke tests (tests/ui) drive the client through this handle.
            // It exposes nothing a player could not reach with dev tools anyway.
            (globalThis as { slotDemo?: AppContext }).slotDemo = ctx;
        }

        if (launch) {
            void this.startLaunched(launch.token);
        } else if (session.loggedIn) {
            socket.start();
            views.show(() => (this.launched ? new SlotView(ctx) : new LobbyView(ctx)));
        } else if (this.launched) {
            views.dialog(t('launch.title'), t('launch.ended'), [{ text: t('launch.close'), onClick: () => this.exit() }]);
        } else {
            views.show(() => new LoginView(ctx));
        }
    }

    /** Trades the launch token for a game session and opens the slot. */
    private async startLaunched(token: string): Promise<void> {
        const { game, session, socket, views } = this.ctx;
        try {
            const s = await game.startSession(token);
            session.startGame(s.token);
        } catch {
            views.dialog(t('launch.title'), t('launch.failed'), [{ text: t('launch.close'), onClick: () => this.exit() }]);
            return;
        }
        socket.start();
        views.show(() => new SlotView(this.ctx));
    }

    /**
     * Leaves a launched game: closes the tab when the browser allows it, and
     * tells the platform page. Only the iframe's parent (phase 4.6.3) gets the
     * message: a new tab opened by the platform site has no opener, so there
     * the site refetches the balance when its own tab gets the focus again.
     */
    private exit(): void {
        const w = globalThis as unknown as Window;
        const target = w.parent !== w ? w.parent : w.opener;
        target?.postMessage({ type: 'close' }, '*');
        w.close();
        // still open (not opened by a script): say so
        setTimeout(() => this.ctx.views.toast(t('launch.closeTab'), 'info', 5), 300);
    }

    onDestroy(): void {
        this.ctx?.socket.stop();
    }

    private makeNav(ctx: AppContext): Nav {
        const show = ctx.views.show.bind(ctx.views);
        return {
            login: (email) => show(() => new LoginView(ctx, email)),
            register: () => show(() => new RegisterView(ctx)),
            verifyEmail: (email, password) => show(() => new VerifyEmailView(ctx, email, password)),
            mfa: (token) => show(() => new MfaView(ctx, token)),
            forgotPassword: (email) => show(() => new ForgotPasswordView(ctx, email)),
            lobby: () => (this.launched ? this.exit() : show(() => new LobbyView(ctx))),
            slot: () => show(() => new SlotView(ctx)),
            member: (tab = 'profile') => show(() => new MemberView(ctx, tab)),
            signedIn: (pair) => {
                ctx.session.set(pair);
                ctx.socket.start();
                show(() => new LobbyView(ctx));
            },
            logout: () => {
                if (this.launched) {
                    ctx.socket.stop();
                    this.exit();
                    return;
                }
                const rt = ctx.session.refreshToken;
                this.loggingOut = true;
                ctx.session.clear();
                if (rt) void ctx.auth.logout(rt).catch(() => undefined);
            },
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
            { text: t('lobby.logout'), style: 'secondary', onClick: () => nav.logout() },
            { text: reason === 'duplicate_login' ? t('kick.playHere') : t('kick.reconnect'), onClick: () => socket.start() },
        ]);
    }
}
