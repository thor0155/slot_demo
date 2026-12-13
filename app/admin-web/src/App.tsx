import { Flex, Result, Spin } from 'antd';
import { Navigate, Route, Routes } from 'react-router';
import type { Permission } from './api/admin';
import { useCan, useSession } from './context';
import Account from './pages/Account';
import Admins from './pages/Admins';
import AuditLogs from './pages/AuditLogs';
import Login from './pages/Login';
import Overview from './pages/Overview';
import Shell from './pages/Shell';

/** A page the role may open; the menu hides it anyway, the backend checks it. */
function Allowed({ perm, children }: { perm: Permission; children: React.ReactNode }) {
    return useCan(perm) ? children : <Result status="403" title="Not allowed" subTitle="Your role cannot open this page." />;
}

export default function AppRoutes() {
    const status = useSession((s) => s.status);
    if (status === 'loading') {
        return (
            <Flex align="center" justify="center" style={{ minHeight: '100vh' }}>
                <Spin size="large" />
            </Flex>
        );
    }
    if (status === 'signedOut') {
        return (
            <Routes>
                <Route path="*" element={<Login />} />
            </Routes>
        );
    }
    return (
        <Routes>
            <Route element={<Shell />}>
                <Route index element={<Overview />} />
                <Route path="admins" element={<Allowed perm="admins.manage"><Admins /></Allowed>} />
                <Route path="audit-logs" element={<Allowed perm="audit.view"><AuditLogs /></Allowed>} />
                <Route path="account" element={<Account />} />
                <Route path="*" element={<Navigate to="/" replace />} />
            </Route>
        </Routes>
    );
}
