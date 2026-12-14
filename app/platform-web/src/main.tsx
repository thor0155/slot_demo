import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { App as AntApp, ConfigProvider } from 'antd';
import enUS from 'antd/locale/en_US';
import zhTW from 'antd/locale/zh_TW';
import { StrictMode, type ReactNode } from 'react';
import { createRoot } from 'react-dom/client';
import { BrowserRouter } from 'react-router';
import { createApi } from './api';
import { ApiError } from './api/errors';
import App from './App';
import { loadConfig } from './config';
import { AppProvider } from './context';
import { I18nProvider, useI18n } from './i18n';
import './styles.css';
import { theme } from './theme';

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

/** Ant Design's own texts (pagination, empty tables) in the player's language. */
function Themed({ children }: { children: ReactNode }) {
    const { lang } = useI18n();
    return (
        <ConfigProvider theme={theme} locale={lang === 'zh-TW' ? zhTW : enUS}>
            <AntApp>{children}</AntApp>
        </ConfigProvider>
    );
}

createRoot(document.getElementById('root')!).render(
    <StrictMode>
        <AppProvider api={api} config={config}>
            <I18nProvider>
                <Themed>
                    <QueryClientProvider client={queries}>
                        <BrowserRouter>
                            <App />
                        </BrowserRouter>
                    </QueryClientProvider>
                </Themed>
            </I18nProvider>
        </AppProvider>
    </StrictMode>,
);
