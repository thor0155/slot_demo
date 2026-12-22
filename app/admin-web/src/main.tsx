import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { App as AntApp, ConfigProvider } from 'antd';
import enUS from 'antd/locale/en_US';
import zhTW from 'antd/locale/zh_TW';
import { StrictMode, type ReactNode } from 'react';
import { createRoot } from 'react-dom/client';
import { BrowserRouter } from 'react-router';
import AppRoutes from './App';
import { createServices, ServicesProvider } from './context';
import { I18nProvider, useI18n } from './i18n';
import './styles.css';
import { theme } from './theme';

const services = createServices();
void services.session.start();

const queries = new QueryClient({ defaultOptions: { queries: { retry: 1, refetchOnWindowFocus: false } } });

/** Ant Design's own texts (pagination, date pickers, empty tables) in the language shown. */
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
        <I18nProvider>
            <Themed>
                <ServicesProvider services={services}>
                    <QueryClientProvider client={queries}>
                        <BrowserRouter>
                            <AppRoutes />
                        </BrowserRouter>
                    </QueryClientProvider>
                </ServicesProvider>
            </Themed>
        </I18nProvider>
    </StrictMode>,
);
