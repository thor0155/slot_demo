// Frame codec of the realtime framework (frameworks/realtime/transport/frame.go):
//
//   | magic u16 | version u8 | type u8 | flags u8 | length u32 | payload |
//
// big endian, one frame per WebSocket binary message.

export const HEADER_SIZE = 9;
export const MAGIC = 0x5754;
export const VERSION = 1;

/** FlagControl marks a framework control frame (e.g. the close notice). */
export const FLAG_CONTROL = 1 << 3;
/** ControlClose: the server's last frame; payload = code u32 + UTF-8 reason. */
export const CONTROL_CLOSE = 1;

export interface Frame {
    type: number;
    flags: number;
    payload: Uint8Array;
}

export function encodeFrame(type: number, payload: Uint8Array = new Uint8Array(0), flags = 0): Uint8Array {
    const buf = new Uint8Array(HEADER_SIZE + payload.length);
    const view = new DataView(buf.buffer);
    view.setUint16(0, MAGIC);
    buf[2] = VERSION;
    buf[3] = type;
    buf[4] = flags;
    view.setUint32(5, payload.length);
    buf.set(payload, HEADER_SIZE);
    return buf;
}

export function decodeFrame(data: ArrayBuffer | Uint8Array): Frame {
    const buf = data instanceof Uint8Array ? data : new Uint8Array(data);
    if (buf.length < HEADER_SIZE) {
        throw new Error('frame: short header');
    }
    const view = new DataView(buf.buffer, buf.byteOffset, buf.byteLength);
    if (view.getUint16(0) !== MAGIC) {
        throw new Error('frame: bad magic');
    }
    if (buf[2] !== VERSION) {
        throw new Error(`frame: unsupported version ${buf[2]}`);
    }
    const length = view.getUint32(5);
    if (length !== buf.length - HEADER_SIZE) {
        throw new Error(`frame: length ${length} does not match body ${buf.length - HEADER_SIZE}`);
    }
    return { type: buf[3], flags: buf[4], payload: buf.subarray(HEADER_SIZE) };
}

export interface CloseNotice {
    code: number;
    reason: string;
}

/** Returns the close notice carried by a control frame, or null for any other frame. */
export function decodeCloseNotice(f: Frame): CloseNotice | null {
    if ((f.flags & FLAG_CONTROL) === 0 || f.type !== CONTROL_CLOSE || f.payload.length < 4) {
        return null;
    }
    const view = new DataView(f.payload.buffer, f.payload.byteOffset, f.payload.byteLength);
    return { code: view.getUint32(0), reason: new TextDecoder().decode(f.payload.subarray(4)) };
}
