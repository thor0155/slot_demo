import catalog from '../../../backend/pkg/apierr/codes.json';

/**
 * The codes the backend says this client must have a text for: its error-code
 * catalog, which go generate writes from pkg/apierr.
 */
export function serverCodes(client: string): string[] {
    return Object.entries(catalog as Record<string, string[]>)
        .filter(([, clients]) => clients.includes(client))
        .map(([code]) => code);
}
