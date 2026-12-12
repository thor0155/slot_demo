import assert from 'node:assert/strict';
import { test } from 'node:test';

import { readLaunch, stripLaunch } from '../assets/scripts/net/launch';
import { GAME_KEY, KeyValueStore, PLAYER_KEY, Session } from '../assets/scripts/net/session';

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

test('a game session has no refresh token and survives a reload of its tab', async () => {
    const store = new MemStore();
    const s = new Session(store, GAME_KEY);
    s.startGame('game-token');
    assert.equal(s.accessToken, 'game-token');
    assert.equal(store.getItem(PLAYER_KEY), null);

    const reloaded = new Session(store, GAME_KEY);
    assert.equal(reloaded.loggedIn, true);
    assert.equal(reloaded.accessToken, 'game-token');
    // nothing to refresh with: the session ends instead of calling auth
    assert.equal(await reloaded.refresh(), false);

    // a player session still needs its refresh token
    store.setItem(PLAYER_KEY, JSON.stringify({ access: 'a', refresh: '', user: null }));
    assert.equal(new Session(store).loggedIn, false);
});
