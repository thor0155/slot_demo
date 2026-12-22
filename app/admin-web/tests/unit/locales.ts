import { langs, messages, type Lang } from '../../src/i18n';

const pluralForm = /_(zero|one|two|few|many|other)$/;

/**
 * A language's texts by base key: a plain text under the form "", a text
 * that changes with a number under each of its plural forms.
 */
function byBase(lang: Lang): Map<string, Map<string, string>> {
    const out = new Map<string, Map<string, string>>();
    for (const [key, text] of Object.entries(messages[lang])) {
        const form = pluralForm.exec(key)?.[1] ?? '';
        const base = form ? key.slice(0, -form.length - 1) : key;
        if (!out.has(base)) out.set(base, new Map());
        out.get(base)!.set(form, text);
    }
    return out;
}

const placeholders = (texts: Iterable<string>) => [...new Set([...texts].flatMap((s) => [...s.matchAll(/\{\{(\w+)\}\}/g)].map((m) => m[1])))].sort();

/**
 * Checks the locale files against each other: the same texts in every
 * language, each plural text in exactly the forms its language's plural
 * rules use (English one and other, Chinese other), the same placeholders,
 * and none empty. Returns the problems found.
 */
export function localeProblems(): string[] {
    const problems: string[] = [];
    const en = byBase('en');
    for (const lang of langs) {
        const texts = byBase(lang);
        const rules = new Intl.PluralRules(lang).resolvedOptions().pluralCategories as string[];
        for (const base of new Set([...en.keys(), ...texts.keys()])) {
            const mine = texts.get(base);
            const source = en.get(base);
            if (!mine || !source) {
                problems.push(`${lang} ${base}: ${mine ? 'not in English' : 'missing'}`);
                continue;
            }
            const plural = !mine.has('');
            const forms = [...mine.keys()].sort();
            const want = plural ? [...rules].sort() : [''];
            if (forms.join() !== want.join()) problems.push(`${lang} ${base}: forms ${forms.join('|')}, want ${want.join('|')}`);
            if (placeholders(mine.values()).join() !== placeholders(source.values()).join()) problems.push(`${lang} ${base}: placeholders differ from English`);
            for (const [form, text] of mine) if (!text.trim()) problems.push(`${lang} ${base}${form && '_' + form}: empty`);
        }
    }
    return problems;
}
