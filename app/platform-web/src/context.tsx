// The API clients and the session, provided to every page.
import { createContext, useContext, useRef, useSyncExternalStore, type ReactNode, type RefObject } from 'react';
import type { Api } from './api';
import type { AppConfig } from './config';
import type { UserInfo } from './api/session';

interface AppContext {
    api: Api;
    config: AppConfig;
    /**
     * The page to open once signed in, when not the lobby. A sign-in sets it
     * before the session: the signed-in routes take over as soon as the
     * session is set, and read it then (a ref, so no render can miss it).
     */
    afterSignIn: RefObject<string | null>;
}

const Ctx = createContext<AppContext | null>(null);

export function AppProvider({ api, config, children }: { api: Api; config: AppConfig; children: ReactNode }) {
    const afterSignIn = useRef<string | null>(null);
    return <Ctx.Provider value={{ api, config, afterSignIn }}>{children}</Ctx.Provider>;
}

export function useApp(): AppContext {
    const v = useContext(Ctx);
    if (!v) throw new Error('useApp outside AppProvider');
    return v;
}

/** The signed-in user, or null; re-renders when the session changes. */
export function useUser(): UserInfo | null {
    const { session } = useApp().api;
    useSyncExternalStore(
        (fn) => session.subscribe(fn),
        () => session.refreshToken + JSON.stringify(session.user),
    );
    return session.loggedIn ? session.user : null;
}
