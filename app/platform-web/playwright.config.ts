// Browser flows against the served site and the running stack
// (task docker:up, task web:up). Uses the Chrome already installed
// (CHROME_PATH overrides), so no browser download is needed.
import { defineConfig } from '@playwright/test';

export default defineConfig({
    testDir: 'tests/ui',
    timeout: 60_000,
    workers: 1,
    reporter: 'list',
    use: {
        baseURL: process.env.WEB_URL ?? 'http://localhost:5175',
        locale: 'en-US',
        headless: true,
        launchOptions: {
            executablePath: process.env.CHROME_PATH ?? 'C:/Program Files/Google/Chrome/Application/chrome.exe',
        },
        screenshot: 'only-on-failure',
    },
});
