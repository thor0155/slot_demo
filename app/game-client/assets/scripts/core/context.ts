// What every view receives: configuration, services and navigation.
import type { AuthApi } from '../api/authApi';
import type { GameApi } from '../api/gameApi';
import type { PaymentApi } from '../api/paymentApi';
import type { PlatformApi } from '../api/platformApi';
import type { AppConfig } from '../config';
import type { Session, TokenPair } from '../net/session';
import type { GameSocket } from '../net/ws';
import type { Store } from './Store';
import type { ViewManager } from './ViewManager';

export type MemberTab = 'profile' | 'security' | 'ledger' | 'rounds' | 'deposit';

export interface Nav {
    login(email?: string): void;
    register(): void;
    verifyEmail(email: string, password: string): void;
    mfa(mfaToken: string): void;
    forgotPassword(email?: string): void;
    lobby(): void;
    slot(): void;
    member(tab?: MemberTab): void;
    /** Stores the tokens, connects the game socket and opens the lobby. */
    signedIn(pair: TokenPair): void;
    logout(): void;
    toggleLang(): void;
}

export interface AppContext {
    config: AppConfig;
    session: Session;
    auth: AuthApi;
    game: GameApi;
    payment: PaymentApi;
    platform: PlatformApi;
    socket: GameSocket;
    store: Store;
    views: ViewManager;
    nav: Nav;
}
