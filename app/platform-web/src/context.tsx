// The API clients and the session, provided to every page.
import { createContext, useContext, useSyncExternalStore, type ReactNode } from 'react';
import type { Api } from './api';
import type { AppConfig } from './config';
import type { UserInfo } from './api/session';

interface AppContext {
    api: Api;
    config: AppConfig;
}

const Ctx = createContext<AppContext | null>(null);

export function AppProvider({ api, config, children }: AppContext & { children: ReactNode }) {
    return <Ctx.Provider value={{ api, config }}>{children}</Ctx.Provider>;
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
