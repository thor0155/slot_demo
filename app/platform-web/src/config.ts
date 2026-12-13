// Runtime config: the nginx image writes window.__APP_CONFIG__ from its
// environment (docker/40-generate-config.sh). An empty value keeps the
// default, the docker-compose ports on localhost.
export interface AppConfig {
    authUrl: string;
    platformUrl: string;
    paymentUrl: string;
}

const defaults: AppConfig = {
    authUrl: 'http://localhost:8081/api/auth/v1',
    platformUrl: 'http://localhost:8087/api/platform/v1',
    paymentUrl: 'http://localhost:8086/api/payment/v1',
};

declare global {
    interface Window {
        __APP_CONFIG__?: Partial<AppConfig>;
    }
}

export function loadConfig(raw: Partial<AppConfig> = window.__APP_CONFIG__ ?? {}): AppConfig {
    const out = { ...defaults };
    for (const k of Object.keys(defaults) as (keyof AppConfig)[]) {
        const v = raw[k];
        if (typeof v === 'string' && v !== '') {
            out[k] = v.replace(/\/+$/, '');
        }
    }
    return out;
}

/**
 * The URL of a file platform serves, such as a game icon: platform gives the
 * path from its origin (/api/platform/v1/...), which is platformUrl's.
 */
export function platformAsset(config: AppConfig, path: string): string {
    return new URL(path, config.platformUrl).toString();
}
