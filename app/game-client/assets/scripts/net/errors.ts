/** An error answered by a backend service: branch on `code`, never on `message` (docs/07-protocol.md). */
export class ApiError extends Error {
    constructor(
        readonly code: string,
        message: string,
        readonly status = 0,
        readonly requestId = '',
    ) {
        super(message);
        this.name = 'ApiError';
    }
}

/** Codes the client produces itself, for failures that never reached a service. */
export const ClientCode = {
    Network: 'NetworkError',
    BadResponse: 'BadResponse',
    Closed: 'ConnectionClosed',
    Timeout: 'Timeout',
} as const;

export function errorCode(err: unknown): string {
    return err instanceof ApiError ? err.code : ClientCode.Network;
}
