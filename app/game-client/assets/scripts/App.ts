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
import { Session } from './net/session';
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

    onLoad(): void {
        view.setDesignResolutionSize(DESIGN_W, DESIGN_H, ResolutionPolicy.SHOW_ALL);

        const config = loadConfig();
        const session = new Session(globalThis.localStorage);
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
            views.show(() => new LoginView(ctx));
            if (!this.loggingOut) views.toast(t('session.expired'), 'error', 4);
            this.loggingOut = false;
        };

        if (DEBUG || /[?&]uitest=1\b/.test(globalThis.location?.search ?? '')) {
            // UI smoke tests (tests/ui) drive the client through this handle.
            // It exposes nothing a player could not reach with dev tools anyway.
            (globalThis as { slotDemo?: AppContext }).slotDemo = ctx;
        }

        if (session.loggedIn) {
            socket.start();
            views.show(() => new LobbyView(ctx));
        } else {
            views.show(() => new LoginView(ctx));
        }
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
            lobby: () => show(() => new LobbyView(ctx)),
            slot: () => show(() => new SlotView(ctx)),
            member: (tab = 'profile') => show(() => new MemberView(ctx, tab)),
            signedIn: (pair) => {
                ctx.session.set(pair);
                ctx.socket.start();
                show(() => new LobbyView(ctx));
            },
            logout: () => {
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
