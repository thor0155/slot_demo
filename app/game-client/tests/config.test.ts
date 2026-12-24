import assert from 'node:assert/strict';
import { test } from 'node:test';

import { coverWaitMs, loadConfig } from '../assets/scripts/config';

test('config: defaults without config.js', () => {
    const c = loadConfig({});
    assert.equal(c.gameUrl, 'http://localhost:8082/api/game/v1');
    assert.deepEqual(c.loading, { fadeInMs: 500, holdMs: 2000, fadeOutMs: 600, connectWaitMs: 6000 });
});

test('config: URLs and the loading screen timing from config.js', () => {
    const c = loadConfig({
        gameUrl: 'https://play.example/api/game/v1/', wsUrl: '',
        loading: { fadeInMs: '800', holdMs: 3000, fadeOutMs: '', connectWaitMs: ' ' },
    });
    assert.equal(c.gameUrl, 'https://play.example/api/game/v1', 'trailing slash trimmed');
    assert.equal(c.wsUrl, 'ws://localhost:8083/ws', 'empty keeps the default');
    assert.deepEqual(c.loading, { fadeInMs: 800, holdMs: 3000, fadeOutMs: 600, connectWaitMs: 6000 });
});

test('config: a bad time keeps the default', () => {
    const c = loadConfig({ loading: { fadeInMs: '-1', holdMs: 'two seconds', fadeOutMs: 60_001, connectWaitMs: '0' } });
    assert.deepEqual(c.loading, { fadeInMs: 500, holdMs: 2000, fadeOutMs: 600, connectWaitMs: 0 });
});

test('the loading screen stays until the logo has been in for holdMs', () => {
    const t = { fadeInMs: 500, holdMs: 2000, fadeOutMs: 600, connectWaitMs: 6000 };
    assert.equal(coverWaitMs(t, 1000, 1000), 2500, 'ready at once: fade in and hold');
    assert.equal(coverWaitMs(t, 1000, 2700), 800);
    assert.equal(coverWaitMs(t, 1000, 9000), 0, 'ready late: lifts at once');
});
