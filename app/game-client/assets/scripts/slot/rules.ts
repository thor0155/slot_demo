// The game rules screen's content: the pages a player reads before and while
// playing, as slot providers show them. Every number comes from
// GET /games/:code, so the rules match the server's math (docs/02-game-service.md).
// No Cocos here: RulesPanel lays the pages out, and the tests read them.
import type { GameDetail } from '../api/gameApi';
import { credits } from '../core/format';
import { t } from '../core/i18n';
import { AUTO_COUNTS, AUTO_STOP_WIN_X } from './SlotController';

/** A paytable row: a symbol and its pays at the bet, for the three count bands. */
export interface PayRow {
    id: number;
    pays: string[];
}

export type RulesBlock =
    | { kind: 'text'; text: string }
    | { kind: 'paytable'; heads: string[]; rows: PayRow[] };

export interface RulesPage {
    title: string;
    blocks: RulesBlock[];
}

const text = (s: string): RulesBlock => ({ kind: 'text', text: s });

/** What `x` hundredths of the bet pay, in credits, rounded down as the server does. */
const payAt = (bet: number, hundredths: number) => credits(Math.floor((bet * hundredths) / 100));

/** "96" for 0.96, "96.28" for 0.9628. */
const percent = (rtp: number) => String(Number((rtp * 100).toFixed(2)));

/**
 * The rules pages for a game at a total bet (in cents): the paytable at that
 * bet, how a win is formed, multiplier orbs, free spins, the buttons, and the
 * game's figures (RTP, maximum win, the malfunction rule, the versions).
 */
export function rulesPages(d: GameDetail, bet: number, clientVersion: string): RulesPage[] {
    const m = d.min_count;
    const paying = d.symbols.filter((s) => s.pays && s.pays.length === 3).reverse(); // highest first
    const scatters = Object.keys(d.scatter_pays).map(Number).sort((a, b) => a - b);
    const scatterPays = scatters
        .map((k, i) => `${k}${i === scatters.length - 1 ? '+' : ''} → ${credits(bet * d.scatter_pays[String(k)])}`)
        .join('   ');
    const orbs = [...d.orb_values].sort((a, b) => a - b);

    return [
        {
            title: t('rules.pays.title'),
            blocks: [
                text(t('rules.pays.forBet', { bet: credits(bet) })),
                {
                    kind: 'paytable',
                    heads: [t('rules.pays.symbol'), `${m}–${m + 1}`, `${m + 2}–${m + 3}`, `${m + 4}+`],
                    rows: paying.map((s) => ({ id: s.id, pays: s.pays!.map((p) => payAt(bet, p)) })),
                },
                text(t('rules.pays.scatter', { pays: scatterPays })),
            ],
        },
        {
            title: t('rules.win.title'),
            blocks: [
                text(t('rules.win.anywhere', { n: m, reels: d.reels, rows: d.rows })),
                text(t('rules.win.tumble')),
                text(t('rules.win.several')),
            ],
        },
        {
            title: t('rules.orbs.title'),
            blocks: [
                text(t('rules.orbs.values', { min: orbs[0] ?? 0, max: orbs[orbs.length - 1] ?? 0 })),
                text(t('rules.orbs.base')),
                text(t('rules.orbs.free')),
            ],
        },
        {
            title: t('rules.free.title'),
            blocks: [
                text(t('rules.free.trigger', { n: d.trigger_scatters, spins: d.free_spins })),
                text(t('rules.free.retrigger', { n: d.retrigger_scatters, spins: d.retrigger_spins })),
                text(t('rules.free.scatter')),
            ],
        },
        {
            title: t('rules.buttons.title'),
            blocks: [
                text(t('rules.buttons.spin', { b: t('slot.spin') })),
                text(t('rules.buttons.bet', { b: t('slot.bet') })),
                text(t('rules.buttons.auto', { b: t('slot.auto', { n: AUTO_COUNTS[0] }), x: AUTO_STOP_WIN_X })),
                text(t('rules.buttons.turbo', { b: t('slot.turboOff') })),
                text(t('rules.buttons.panels', { history: t('slot.history'), rules: t('slot.rules') })),
                text(t('rules.buttons.close', { b: t('slot.close') })),
            ],
        },
        {
            title: t('rules.info.title'),
            blocks: [
                text(t('rules.info.rtp', { rtp: percent(d.rtp) })),
                text(t('rules.info.maxWin', { x: d.max_win_x })),
                text(t('rules.info.server')),
                text(t('rules.info.malfunction')),
                text(t('rules.info.version', { game: d.version, client: clientVersion })),
            ],
        },
    ];
}
