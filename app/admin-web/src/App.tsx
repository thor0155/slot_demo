import { Flex, Result, Spin } from 'antd';
import { Navigate, Route, Routes } from 'react-router';
import type { Permission } from './api/admin';
import { useSession } from './context';
import { useI18n } from './i18n';
import Account from './pages/Account';
import Admins from './pages/Admins';
import Announcements from './pages/Announcements';
import Approvals from './pages/Approvals';
import AuditLogs from './pages/AuditLogs';
import Dashboard from './pages/Dashboard';
import Games from './pages/Games';
import Login from './pages/Login';
import MemberDetail from './pages/MemberDetail';
import Members from './pages/Members';
import Online from './pages/Online';
import PaymentReports from './pages/PaymentReports';
import Reconciliation, { ReconRunPage } from './pages/Reconciliation';
import Revenue from './pages/Revenue';
import Shell from './pages/Shell';
import { BetsPage, LedgerPage, PaymentsPage } from './pages/records';
import TopPlayers from './pages/TopPlayers';

/** A page the role may open; the menu hides it anyway, the backend checks it. */
function Allowed({ perm, children }: { perm: Permission | Permission[]; children: React.ReactNode }) {
    const permissions = useSession((s) => s.admin?.permissions ?? []);
    const { t } = useI18n();
    return [perm].flat().some((p) => permissions.includes(p)) ? (
        children
    ) : (
        <Result status="403" title={t('common.notAllowed')} subTitle={t('common.notAllowedPage')} />
    );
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
                <Route index element={<Allowed perm="members.view"><Dashboard /></Allowed>} />
                <Route path="members" element={<Allowed perm="members.view"><Members /></Allowed>} />
                <Route path="members/:id" element={<Allowed perm="members.view"><MemberDetail /></Allowed>} />
                <Route path="ledger" element={<Allowed perm="members.view"><LedgerPage /></Allowed>} />
                <Route path="bets" element={<Allowed perm="members.view"><BetsPage /></Allowed>} />
                <Route path="payments" element={<Allowed perm="members.view"><PaymentsPage /></Allowed>} />
                <Route path="online" element={<Allowed perm="members.view"><Online /></Allowed>} />
                <Route path="approvals" element={<Allowed perm={['wallet.adjust', 'wallet.bonus']}><Approvals /></Allowed>} />
                <Route path="revenue" element={<Allowed perm="reports.view"><Revenue /></Allowed>} />
                <Route path="top-players" element={<Allowed perm="reports.view"><TopPlayers /></Allowed>} />
                <Route path="payment-reports" element={<Allowed perm="reports.view"><PaymentReports /></Allowed>} />
                <Route path="reconciliation" element={<Allowed perm="recon.manage"><Reconciliation /></Allowed>} />
                <Route path="reconciliation/:id" element={<Allowed perm="recon.manage"><ReconRunPage /></Allowed>} />
                <Route path="games" element={<Allowed perm="catalog.manage"><Games /></Allowed>} />
                <Route path="announcements" element={<Allowed perm="catalog.manage"><Announcements /></Allowed>} />
                <Route path="admins" element={<Allowed perm="admins.manage"><Admins /></Allowed>} />
                <Route path="audit-logs" element={<Allowed perm="audit.view"><AuditLogs /></Allowed>} />
                <Route path="account" element={<Account />} />
                <Route path="*" element={<Navigate to="/" replace />} />
            </Route>
        </Routes>
    );
}
