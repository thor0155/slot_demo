// Runtime configuration. The nginx container writes config.js from
// environment variables at start (docs/05-game-client.md); without it (editor
// preview) the client talks to the local docker-compose stack. The client
// talks to game only: the platform site owns sign-in, wallet and top-ups.

/** The loading screen's timing (ViewManager.cover), in milliseconds. */
export interface LoadingConfig {
    /** The logo fades in over the background. */
    fadeInMs: number;
    /** The logo stays at least this long once fully in, even when the game is ready sooner. */
    holdMs: number;
    /** It fades out onto the game. */
    fadeOutMs: number;
    /** How long it waits for the first connection before lifting anyway. */
    connectWaitMs: number;
}

export interface AppConfig {
    gameUrl: string;
    wsUrl: string;
    loading: LoadingConfig;
}

export const CLIENT_VERSION = '0.2.0';

/** The longest any loading screen time may be set to. */
export const LOADING_MAX_MS = 60_000;

const defaults: AppConfig = {
    gameUrl: 'http://localhost:8082/api/game/v1',
    wsUrl: 'ws://localhost:8083/ws',
    loading: { fadeInMs: 500, holdMs: 2000, fadeOutMs: 600, connectWaitMs: 6000 },
};

type Injected = Partial<Record<'gameUrl' | 'wsUrl', unknown>> & { loading?: Partial<Record<keyof LoadingConfig, unknown>> };

/** A time from config.js: a number or a numeric string, 0 to LOADING_MAX_MS; anything else is undefined. */
function ms(v: unknown): number | undefined {
    const n = typeof v === 'number' ? v : typeof v === 'string' && v.trim() !== '' ? Number(v) : NaN;
    return Number.isFinite(n) && n >= 0 && n <= LOADING_MAX_MS ? Math.round(n) : undefined;
}

export function loadConfig(injected: Injected = (globalThis as { __APP_CONFIG__?: Injected }).__APP_CONFIG__ ?? {}): AppConfig {
    const cfg: AppConfig = { ...defaults, loading: { ...defaults.loading } };
    for (const k of ['gameUrl', 'wsUrl'] as const) {
        const v = injected[k];
        if (typeof v === 'string' && v !== '') {
            cfg[k] = v.replace(/\/+$/, '');
        }
    }
    for (const k of Object.keys(defaults.loading) as (keyof LoadingConfig)[]) {
        const v = ms(injected.loading?.[k]);
        if (v !== undefined) cfg.loading[k] = v; // an empty or bad value keeps the default
    }
    return cfg;
}

/** How long the loading screen still stays: until the logo, faded in, has shown for holdMs. */
export function coverWaitMs(t: LoadingConfig, shownAt: number, now: number): number {
    return Math.max(0, shownAt + t.fadeInMs + t.holdMs - now);
}
