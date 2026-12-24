import assert from 'node:assert/strict';
import { beforeEach, test } from 'node:test';

import type { GameDetail } from '../assets/scripts/api/gameApi';
import { setLang } from '../assets/scripts/core/i18n';
import { Sym } from '../assets/scripts/slot/grid';
import { hintText, Hints, introCards, KV, resetIntroShown } from '../assets/scripts/slot/hints';

const detail = {
    code: 'cosmic-cascade', min_count: 8, orb_values: [5, 2, 100, 10], trigger_scatters: 4, free_spins: 10,
} as GameDetail;

/** An in-memory localStorage. */
const memory = (): KV & { data: Map<string, string> } => {
    const data = new Map<string, string>();
    return { data, getItem: (k) => data.get(k) ?? null, setItem: (k, v) => void data.set(k, v) };
};

beforeEach(() => {
    setLang('en');
    resetIntroShown();
});

test('intro: three cards with the game\'s numbers', () => {
    const cards = introCards(detail);
    assert.deepEqual(cards.map((c) => c.title), ['Pay anywhere', 'Multiplier orbs', 'Free spins']);
    assert.match(cards[0].text, /^8 or more/);
    assert.match(cards[1].text, /×2 to ×100/);
    assert.match(cards[2].text, /4 black holes award 10 free spins/);
    assert.deepEqual(cards.map((c) => c.icon), [Sym.Star, 1100, Sym.Scatter]);
});

test('intro: once per page load, until "Don\'t show again" hides it for good', () => {
    const kv = memory();
    assert.equal(new Hints('cosmic-cascade', kv).takeIntro(), true);
    assert.equal(new Hints('cosmic-cascade', kv).takeIntro(), false, 'the view rebuilt (language switch)');
    resetIntroShown(); // the page is loaded again
    const h = new Hints('cosmic-cascade', kv);
    assert.equal(h.takeIntro(), true, 'not hidden: it shows again');
    h.hideIntro();
    resetIntroShown();
    assert.equal(new Hints('cosmic-cascade', kv).takeIntro(), false);
    assert.equal(new Hints('other-game', kv).takeIntro(), true, 'kept per game');
});

test('hints: each feature once, remembered across loads', () => {
    const kv = memory();
    const h = new Hints('cosmic-cascade', kv);
    assert.equal(h.first('multiplier'), true);
    assert.equal(h.first('multiplier'), false);
    assert.equal(h.first('freeSpins'), true);
    assert.equal(new Hints('cosmic-cascade', kv).first('freeSpins'), false);
    assert.equal(new Hints('other-game', kv).first('freeSpins'), true);
});

test('hints: a broken or missing storage never throws', () => {
    const kv = memory();
    kv.data.set('slotdemo.hints.cosmic-cascade', '{not json');
    assert.equal(new Hints('cosmic-cascade', kv).first('multiplier'), true);
    const broken: KV = { getItem: () => { throw new Error('denied'); }, setItem: () => { throw new Error('denied'); } };
    const h = new Hints('cosmic-cascade', broken);
    assert.equal(h.takeIntro(), true);
    assert.equal(h.first('multiplier'), true);
    h.hideIntro();
});

test('hints: a localStorage that throws when read (storage blocked) never throws either', () => {
    const was = Object.getOwnPropertyDescriptor(globalThis, 'localStorage');
    Object.defineProperty(globalThis, 'localStorage', { configurable: true, get: () => { throw new Error('SecurityError'); } });
    try {
        const h = new Hints('cosmic-cascade');
        assert.equal(h.takeIntro(), true);
        h.hideIntro();
        assert.equal(h.first('freeSpins'), true);
    } finally {
        if (was) Object.defineProperty(globalThis, 'localStorage', was);
        else delete (globalThis as { localStorage?: unknown }).localStorage;
    }
});

test('hints: every hint has a text in both languages', () => {
    for (const lang of ['en', 'zh-TW'] as const) {
        setLang(lang);
        for (const h of ['multiplier', 'freeSpins'] as const) assert.ok(hintText(h).length > 10, `${lang} ${h}`);
    }
    setLang('en');
});
