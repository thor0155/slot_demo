// What every view receives: configuration, services and navigation.
import type { GameApi } from '../api/gameApi';
import type { AppConfig } from '../config';
import type { Session } from '../net/session';
import type { GameSocket } from '../net/ws';
import type { Store } from './Store';
import type { ViewManager } from './ViewManager';

export interface Nav {
    /** Leaves the game: tells the platform page to close it (docs/11-platform-web.md). */
    exit(): void;
    toggleLang(): void;
}

export interface AppContext {
    config: AppConfig;
    session: Session;
    game: GameApi;
    socket: GameSocket;
    store: Store;
    views: ViewManager;
    nav: Nav;
}
