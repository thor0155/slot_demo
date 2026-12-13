import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { App as AntApp, ConfigProvider } from 'antd';
import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { BrowserRouter } from 'react-router';
import AppRoutes from './App';
import { createServices, ServicesProvider } from './context';
import './styles.css';
import { theme } from './theme';

const services = createServices();
void services.session.start();

const queries = new QueryClient({ defaultOptions: { queries: { retry: 1, refetchOnWindowFocus: false } } });

createRoot(document.getElementById('root')!).render(
    <StrictMode>
        <ConfigProvider theme={theme}>
            <AntApp>
                <ServicesProvider services={services}>
                    <QueryClientProvider client={queries}>
                        <BrowserRouter>
                            <AppRoutes />
                        </BrowserRouter>
                    </QueryClientProvider>
                </ServicesProvider>
            </AntApp>
        </ConfigProvider>
    </StrictMode>,
);
