import assert from 'node:assert/strict';
import { test } from 'node:test';

import { CONTROL_CLOSE, decodeCloseNotice, decodeFrame, encodeFrame, FLAG_CONTROL } from '../assets/scripts/net/protocol/frame';
import { MsgType, packPayload, unpackPayload } from '../assets/scripts/net/protocol/messages';

test('frame header matches the Go codec', () => {
    // transport.EncodeFrame(Message{Type: 10, Payload: []byte{0xAA, 0xBB}})
    const f = encodeFrame(10, new Uint8Array([0xaa, 0xbb]));
    assert.deepEqual([...f], [0x57, 0x54, 1, 10, 0, 0, 0, 0, 2, 0xaa, 0xbb]);
    const d = decodeFrame(f.buffer as ArrayBuffer);
    assert.equal(d.type, 10);
    assert.equal(d.flags, 0);
    assert.deepEqual([...d.payload], [0xaa, 0xbb]);
});

test('empty payload', () => {
    const f = encodeFrame(MsgType.Ping);
    assert.equal(f.length, 9);
    assert.equal(decodeFrame(f).payload.length, 0);
});

test('rejects malformed frames', () => {
    assert.throws(() => decodeFrame(new Uint8Array([0x57, 0x54, 1])), /short header/);
    const bad = encodeFrame(1, new Uint8Array([1]));
    bad[0] = 0;
    assert.throws(() => decodeFrame(bad), /bad magic/);
    const ver = encodeFrame(1);
    ver[2] = 2;
    assert.throws(() => decodeFrame(ver), /version/);
    const short = encodeFrame(1, new Uint8Array([1, 2, 3])).subarray(0, 11);
    assert.throws(() => decodeFrame(short), /length/);
});

test('close notice', () => {
    const reason = new TextEncoder().encode('handshake rejected');
    const payload = new Uint8Array(4 + reason.length);
    new DataView(payload.buffer).setUint32(0, 4002);
    payload.set(reason, 4);
    const n = decodeCloseNotice(decodeFrame(encodeFrame(CONTROL_CLOSE, payload, FLAG_CONTROL)));
    assert.deepEqual(n, { code: 4002, reason: 'handshake rejected' });
    assert.equal(decodeCloseNotice(decodeFrame(encodeFrame(CONTROL_CLOSE, payload))), null);
});

test('payloads use msgpack maps keyed by the Go tags', () => {
    const p = packPayload({ req_id: 'abcdefgh', game_code: 'cosmic-cascade', bet: 100 });
    assert.equal(p[0], 0x83); // fixmap with 3 entries
    assert.deepEqual(unpackPayload(p), { req_id: 'abcdefgh', game_code: 'cosmic-cascade', bet: 100 });
    assert.deepEqual(unpackPayload(new Uint8Array(0)), {});
});
