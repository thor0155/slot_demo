// Runtime configuration. The nginx container writes config.js from
// environment variables at start (docs/05-game-client.md); without it (editor
// preview) the client talks to the local docker-compose stack. The client
// talks to game only: the platform site owns sign-in, wallet and top-ups.

export interface AppConfig {
    gameUrl: string;
    wsUrl: string;
}

export const CLIENT_VERSION = '0.2.0';

const defaults: AppConfig = {
    gameUrl: 'http://localhost:8082/api/game/v1',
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
