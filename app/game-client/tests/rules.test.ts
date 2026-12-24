import assert from 'node:assert/strict';
import { test } from 'node:test';

import type { GameDetail } from '../assets/scripts/api/gameApi';
import { setLang, tables } from '../assets/scripts/core/i18n';
import { RulesBlock, rulesPages } from '../assets/scripts/slot/rules';
import { AUTO_STOP_WIN_X } from '../assets/scripts/slot/SlotController';

// What GET /games/cosmic-cascade answers, trimmed to two paying symbols.
const detail: GameDetail = {
    code: 'cosmic-cascade',
    name: 'Cosmic Cascade',
    version: '1.0.0',
    reels: 6,
    rows: 5,
    min_count: 8,
    bets: [100, 200, 500],
    symbols: [
        { id: 1, name: 'CRYSTAL_BLUE', pays: [25, 75, 200] },
        { id: 9, name: 'STAR', pays: [1000, 2500, 5000] },
        { id: 10, name: 'SCATTER' },
    ],
    orb_values: [5, 2, 100, 10],
    scatter_pays: { '4': 3, '5': 5, '6': 100 },
    trigger_scatters: 4,
    free_spins: 10,
    retrigger_scatters: 3,
    retrigger_spins: 5,
    max_win_x: 5000,
    rtp: 0.96,
};

const texts = (blocks: RulesBlock[]) => blocks.flatMap((b) => (b.kind === 'text' ? [b.text] : []));
const all = (bet = 100) => rulesPages(detail, bet, '0.2.0').flatMap((p) => [p.title, ...texts(p.blocks)]).join('\n');

test('rules: six pages, each with a title and something on it', () => {
    setLang('en');
    const pages = rulesPages(detail, 100, '0.2.0');
    assert.deepEqual(pages.map((p) => p.title), ['Paytable', 'How to win', 'Multiplier orbs', 'Free spins', 'Buttons', 'Game information']);
    for (const p of pages) assert.ok(p.blocks.length > 0, p.title);
});

test('rules: the paytable pays at the bet being played, highest symbol first', () => {
    setLang('en');
    const table = rulesPages(detail, 200, '0.2.0')[0].blocks.find((b) => b.kind === 'paytable');
    assert.ok(table && table.kind === 'paytable');
    assert.deepEqual(table.heads, ['Symbol', '8–9', '10–11', '12+']);
    // pays are hundredths of the total bet: STAR's 1000 at a 2.00 bet is 20.00
    assert.deepEqual(table.rows, [
        { id: 9, pays: ['20.00', '50.00', '100.00'] },
        { id: 1, pays: ['0.50', '1.50', '4.00'] },
    ]);
    assert.match(all(200), /Pays for a total bet of 2\.00/);
    // black holes pay in total bets; the highest count is "or more"
    assert.match(all(200), /4 → 6\.00 {3}5 → 10\.00 {3}6\+ → 200\.00/);
});

test('rules: the figures come from the server', () => {
    setLang('en');
    const s = all();
    assert.match(s, /6 reels of 5 symbols\. 8 or more/);
    assert.match(s, /worth ×2 to ×100/);
    assert.match(s, /4 or more black holes .* award 10 free spins/);
    assert.match(s, /3 or more black holes add 5 more/);
    assert.match(s, new RegExp(`wins ${AUTO_STOP_WIN_X}× the total bet`));
    assert.match(s, /\(RTP\) is 96%/);
    assert.match(s, /maximum win is 5000×/);
    assert.match(s, /A malfunction voids all pays and plays\./);
    assert.match(s, /Game version 1\.0\.0, client 0\.2\.0/);

    // another model's numbers show up as they are
    const other = rulesPages({ ...detail, trigger_scatters: 5, max_win_x: 2000, rtp: 0.9628 }, 100, '0.2.0')
        .flatMap((p) => texts(p.blocks)).join('\n');
    assert.match(other, /5 or more black holes .* award/);
    assert.match(other, /maximum win is 2000×/);
    assert.match(other, /\(RTP\) is 96\.28%/);
});

test('rules: every text is filled in, in every language', () => {
    for (const lang of Object.keys(tables) as (keyof typeof tables)[]) {
        setLang(lang);
        const s = all();
        assert.doesNotMatch(s, /\{\{/, `${lang}: a parameter left unfilled`);
        assert.doesNotMatch(s, /rules\./, `${lang}: a key with no text`);
    }
    setLang('en');
});
