// Runtime configuration. The nginx container writes config.js from
// environment variables at start (docs/05-game-client.md); without it (editor
// preview) the client talks to the local docker-compose stack.

export interface AppConfig {
    authUrl: string;
    gameUrl: string;
    paymentUrl: string;
    platformUrl: string;
    wsUrl: string;
}

export const CLIENT_VERSION = '0.1.0';

const defaults: AppConfig = {
    authUrl: 'http://localhost:8081/api/auth/v1',
    gameUrl: 'http://localhost:8082/api/game/v1',
    paymentUrl: 'http://localhost:8086/api/payment/v1',
    platformUrl: 'http://localhost:8087/api/platform/v1',
    wsUrl: 'ws://localhost:8083/ws',
};

export function loadConfig(): AppConfig {
    const injected = (globalThis as { __APP_CONFIG__?: Partial<AppConfig> }).__APP_CONFIG__ ?? {};
    const cfg = { ...defaults };
    for (const k of Object.keys(defaults) as (keyof AppConfig)[]) {
        const v = injected[k];
        if (typeof v === 'string' && v !== '') {
            cfg[k] = v.replace(/\/+$/, '');
        }
    }
    return cfg;
}
