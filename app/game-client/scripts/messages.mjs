// Writes assets/scripts/core/messages.ts from locales/<lang>.json: the Cocos
// build cannot import JSON into a script, so the texts are kept as JSON (the
// format the web apps and translation tools use) and compiled to TypeScript.
// Run it after editing a locale: npm run messages. A test fails while the two
// differ.
import { readFileSync, writeFileSync } from 'node:fs';

const root = new URL('../', import.meta.url);
const read = (lang) => JSON.parse(readFileSync(new URL(`locales/${lang}.json`, root), 'utf8'));
const body = (table) =>
    Object.entries(table)
        .map(([k, v]) => `    ${JSON.stringify(k)}: ${JSON.stringify(v)},`)
        .join('\n');

const out = `// Generated from locales/*.json by \`npm run messages\`: edit those, not this file.

export const en = {
${body(read('en'))}
};

export type MessageKey = keyof typeof en;

export const zhTW: Record<MessageKey, string> = {
${body(read('zh-TW'))}
};
`;

writeFileSync(new URL('assets/scripts/core/messages.ts', root), out);
