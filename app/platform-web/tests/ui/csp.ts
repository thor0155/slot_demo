// Playwright's test, failing any flow in which the Content Security Policy
// (the site's nginx, docker/) refuses something: a script, a style, a call,
// in the page or a frame it opens, or a frame it is not allowed in. Specs
// import test and expect from here.
import { expect, test as base } from '@playwright/test';

export const test = base.extend<{ csp: void }>({
    csp: [
        async ({ context }, use) => {
            const refused: string[] = [];
            await context.exposeFunction('__cspRefused', (v: string) => refused.push(v));
            await context.addInitScript(() =>
                document.addEventListener('securitypolicyviolation', (e) =>
                    (window as unknown as { __cspRefused: (v: string) => void }).__cspRefused(
                        `${location.origin}: ${e.violatedDirective} ${e.blockedURI}`,
                    ),
                ),
            );
            // frame-ancestors: the refused frame never runs, only its parent logs it
            context.on('console', (m) => {
                if (m.text().includes('Content Security Policy')) refused.push(m.text());
            });
            await use();
            expect(refused, 'refused by the Content Security Policy').toEqual([]);
        },
        { auto: true },
    ],
});

export { expect };
export type { APIRequestContext, Page } from '@playwright/test';
