// The intro cards shown when the game opens, and the short hints shown the
// first time a feature happens. What the player has already seen is kept in
// localStorage, per game. No Cocos here: IntroPanel and SlotView show them,
// and the tests read them.
import type { GameDetail } from '../api/gameApi';
import { t } from '../core/i18n';
import { Sym } from './grid';

/** A feature the game explains once, when it first happens. */
export type Hint = 'multiplier' | 'freeSpins';

/** An intro card: a symbol to draw (an orb is 1000+v), a title and a text. */
export interface IntroCard {
    icon: number;
    title: string;
    text: string;
}

/** The part of Storage this needs; localStorage in the browser. */
export interface KV {
    getItem(key: string): string | null;
    setItem(key: string, value: string): void;
}

/** The game's three features, with its numbers from GET /games/:code. */
export function introCards(d: GameDetail): IntroCard[] {
    const orbs = [...d.orb_values].sort((a, b) => a - b);
    const max = orbs[orbs.length - 1] ?? 0;
    return [
        { icon: Sym.Star, title: t('intro.pays.title'), text: t('intro.pays.text', { n: d.min_count }) },
        { icon: 1000 + max, title: t('intro.orbs.title'), text: t('intro.orbs.text', { min: orbs[0] ?? 0, max }) },
        { icon: Sym.Scatter, title: t('intro.free.title'), text: t('intro.free.text', { n: d.trigger_scatters, spins: d.free_spins }) },
    ];
}

/** The text of a hint. */
export function hintText(h: Hint): string {
    return t(h === 'multiplier' ? 'hint.multiplier' : 'hint.freeSpins');
}

// The intro shows once per page load (switching language rebuilds the
// view; it is not shown again), unless "Don't show again" hid it for good.
const introShown = new Set<string>();

export class Hints {
    private readonly introKey: string;
    private readonly seenKey: string;

    constructor(private readonly game: string, private readonly kv: KV | undefined = globalThis.localStorage) {
        this.introKey = `slotdemo.intro.${game}`;
        this.seenKey = `slotdemo.hints.${game}`;
    }

    /** Whether to show the intro now; a true answer counts as shown. */
    takeIntro(): boolean {
        if (introShown.has(this.game) || this.get(this.introKey) === 'hidden') return false;
        introShown.add(this.game);
        return true;
    }

    /** "Don't show again". */
    hideIntro(): void {
        this.set(this.introKey, 'hidden');
    }

    /** True the first time a feature happens (ever, in this browser); false after. */
    first(h: Hint): boolean {
        let seen: string[] = [];
        try {
            const v = JSON.parse(this.get(this.seenKey) ?? '[]');
            if (Array.isArray(v)) seen = v;
        } catch {
            // a broken value counts as nothing seen
        }
        if (seen.includes(h)) return false;
        this.set(this.seenKey, JSON.stringify([...seen, h]));
        return true;
    }

    private get(k: string): string | null {
        try {
            return this.kv?.getItem(k) ?? null;
        } catch {
            return null; // storage unavailable
        }
    }

    private set(k: string, v: string): void {
        try {
            this.kv?.setItem(k, v);
        } catch {
            // storage unavailable: the intro and hints show again next time
        }
    }
}

/** Forgets which intros were shown in this page load (tests). */
export function resetIntroShown(): void {
    introShown.clear();
}
