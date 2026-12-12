import type { AppConfig } from '../config';
import { AuthApi } from './auth';
import { HttpClient, type FetchFn } from './http';
import { PaymentApi } from './payment';
import { PlatformApi } from './platform';
import { Session, type KeyValueStore } from './session';

export interface Api {
    session: Session;
    auth: AuthApi;
    platform: PlatformApi;
    payment: PaymentApi;
}

/** Builds the API clients around one session. */
export function createApi(config: AppConfig, store: KeyValueStore, fetchFn?: FetchFn): Api {
    const session = new Session(store);
    const auth = new AuthApi(new HttpClient(config.authUrl, session, fetchFn));
    session.setRefresher((token) => auth.refresh(token));
    return {
        session,
        auth,
        platform: new PlatformApi(new HttpClient(config.platformUrl, session, fetchFn)),
        payment: new PaymentApi(new HttpClient(config.paymentUrl, session, fetchFn)),
    };
}
