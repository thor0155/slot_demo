import react from '@vitejs/plugin-react';
import { defineConfig } from 'vitest/config';

// The admin API is same-origin (the refresh token is a SameSite=Strict
// cookie): nginx proxies /api/admin/ and the dashboard's /ws in the image,
// Vite does it here.
export default defineConfig({
    plugins: [react()],
    server: {
        port: 5174,
        proxy: {
            '/api/admin': process.env.ADMIN_API ?? 'http://localhost:8084',
            '/ws': { target: process.env.ADMIN_WS ?? 'ws://localhost:8085', ws: true },
        },
    },
    test: {
        environment: 'jsdom',
        include: ['tests/unit/**/*.test.{ts,tsx}'],
        setupFiles: ['tests/unit/setup.ts'],
    },
});
