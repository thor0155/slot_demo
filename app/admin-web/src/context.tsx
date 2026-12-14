import { createContext, useContext, type ReactNode } from 'react';
import { useStore } from 'zustand';
import type { Permission } from './api/admin';
import { AdminApi } from './api/admin';
import { HttpClient, type FetchFn } from './api/http';
import { browserSocket, type SocketFactory } from './live/client';
import { openChannel, SessionManager, webLock, type SessionState } from './session';

export interface Services {
    api: AdminApi;
    session: SessionManager;
    /** Opens the live dashboard's WebSocket. */
    socket: SocketFactory;
}

/** Builds the API client and the session of the app (the base is same-origin). */
export function createServices(
    fetchFn?: FetchFn,
    session = new SessionManager(webLock, openChannel()),
    socket: SocketFactory = browserSocket,
): Services {
    const api = new AdminApi(new HttpClient('/api/admin/v1', session, fetchFn));
    session.attach(api);
    return { api, session, socket };
}

const Ctx = createContext<Services | null>(null);

export function ServicesProvider({ services, children }: { services: Services; children: ReactNode }) {
    return <Ctx.Provider value={services}>{children}</Ctx.Provider>;
}

export function useServices(): Services {
    const s = useContext(Ctx);
    if (!s) throw new Error('no services');
    return s;
}

export function useSession<T>(select: (s: SessionState) => T): T {
    return useStore(useServices().session.store, select);
}

/** Whether the signed-in admin may do p (the backend checks it anyway). */
export function useCan(p: Permission): boolean {
    return useSession((s) => s.admin?.permissions.includes(p) ?? false);
}
