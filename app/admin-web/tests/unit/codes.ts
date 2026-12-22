import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

/**
 * The codes the backend says this client must have a text for: its error-code
 * catalog, which go generate writes from pkg/apierr. Read when a test runs,
 * not imported: the image build type-checks the tests with only this app in
 * its context. The path is from this file (__dirname, which vitest sets;
 * import.meta.url is not a file: URL under jsdom), whatever the cwd.
 */
export function serverCodes(client: string): string[] {
    const catalog: Record<string, string[]> = JSON.parse(readFileSync(resolve(__dirname, '../../../backend/pkg/apierr/codes.json'), 'utf8'));
    return Object.entries(catalog)
        .filter(([, clients]) => clients.includes(client))
        .map(([code]) => code);
}
