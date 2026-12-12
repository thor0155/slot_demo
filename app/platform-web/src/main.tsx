import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { BrowserRouter } from 'react-router';
import { createApi } from './api';
import { ApiError } from './api/errors';
import App from './App';
import { loadConfig } from './config';
import { AppProvider } from './context';
import { I18nProvider } from './i18n';
import './styles.css';

const config = loadConfig();
const api = createApi(config, window.localStorage);
api.session.listen(window);
const queries = new QueryClient({
    defaultOptions: {
        queries: {
            // a refused request (4xx) is not retried; a network failure is, once
            retry: (count, err) => !(err instanceof ApiError && err.status >= 400 && err.status < 500) && count < 1,
            staleTime: 5_000,
        },
    },
});

createRoot(document.getElementById('root')!).render(
    <StrictMode>
        <AppProvider api={api} config={config}>
            <I18nProvider>
                <QueryClientProvider client={queries}>
                    <BrowserRouter>
                        <App />
                    </BrowserRouter>
                </QueryClientProvider>
            </I18nProvider>
        </AppProvider>
    </StrictMode>,
);
