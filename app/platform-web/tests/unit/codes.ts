import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

/**
 * The codes the backend says this client must have a text for: its error-code
 * catalog, which go generate writes from pkg/apierr. Read when a test runs,
 * from the app's directory (where vitest runs), not imported: the image
 * build type-checks the tests with only this app in its context.
 */
export function serverCodes(client: string): string[] {
    const catalog: Record<string, string[]> = JSON.parse(readFileSync(resolve(process.cwd(), '../backend/pkg/apierr/codes.json'), 'utf8'));
    return Object.entries(catalog)
        .filter(([, clients]) => clients.includes(client))
        .map(([code]) => code);
}
