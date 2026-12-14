import { configure } from '@testing-library/react';

// What antd needs from a browser that jsdom lacks.
Object.defineProperty(window, 'matchMedia', {
    writable: true,
    value: (query: string) => ({
        matches: false,
        media: query,
        onchange: null,
        addListener: () => {},
        removeListener: () => {},
        addEventListener: () => {},
        removeEventListener: () => {},
        dispatchEvent: () => false,
    }),
});

class NoResizeObserver {
    observe() {}
    unobserve() {}
    disconnect() {}
}
(globalThis as { ResizeObserver?: unknown }).ResizeObserver ??= NoResizeObserver;

// antd pages render slowly under jsdom when every test file runs at once.
configure({ asyncUtilTimeout: 5000 });
