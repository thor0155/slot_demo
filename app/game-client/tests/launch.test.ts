import assert from 'node:assert/strict';
import { test } from 'node:test';

import { readLaunch, stripLaunch } from '../assets/scripts/net/launch';
import { GAME_KEY, KeyValueStore, Session } from '../assets/scripts/net/session';

class MemStore implements KeyValueStore {
    m = new Map<string, string>();
    getItem(k: string) { return this.m.get(k) ?? null; }
    setItem(k: string, v: string) { this.m.set(k, v); }
    removeItem(k: string) { this.m.delete(k); }
}

test('reads the launch token and a known language', () => {
    assert.deepEqual(readLaunch('?launch=abc&lang=zh-TW'), { token: 'abc', lang: 'zh-TW' });
    assert.deepEqual(readLaunch('?launch=abc&lang=fr'), { token: 'abc', lang: null });
    assert.equal(readLaunch('?lang=en'), null);
    assert.equal(readLaunch(''), null);
});

test('strips the launch token and language, keeps the rest', () => {
    assert.equal(stripLaunch('http://g.example/play?skin=dark&launch=abc&lang=en#x'), 'http://g.example/play?skin=dark#x');
    assert.equal(stripLaunch('http://g.example/?launch=abc'), 'http://g.example/');
});

test('the game session survives a reload of its tab and ends once', () => {
    const store = new MemStore();
    const s = new Session(store);
    assert.equal(s.active, false);
    s.start('game-token', 'cosmic-cascade');
    assert.equal(store.getItem(GAME_KEY), JSON.stringify({ access: 'game-token', game: 'cosmic-cascade' }));

    const reloaded = new Session(store);
    assert.equal(reloaded.active, true);
    assert.equal(reloaded.accessToken, 'game-token');
    assert.equal(reloaded.gameCode, 'cosmic-cascade');
    let ended = 0;
    reloaded.onEnded = () => ended++;
    reloaded.clear();
    reloaded.clear();
    assert.equal(ended, 1);
    assert.equal(store.getItem(GAME_KEY), null);

    store.setItem(GAME_KEY, '{broken');
    assert.equal(new Session(store).active, false);
    // kept before sessions were bound to their game: launch again
    store.setItem(GAME_KEY, JSON.stringify({ access: 'old-token' }));
    assert.equal(new Session(store).active, false);
});
