import { describe, expect, it } from 'vitest';
import { loadConfig } from '../../src/config';

describe('loadConfig', () => {
    it('keeps the defaults for empty values and trims trailing slashes', () => {
        const c = loadConfig({ authUrl: '', platformUrl: 'https://p.example/api/platform/v1/' });
        expect(c.authUrl).toBe('http://localhost:8081/api/auth/v1');
        expect(c.platformUrl).toBe('https://p.example/api/platform/v1');
    });
});
