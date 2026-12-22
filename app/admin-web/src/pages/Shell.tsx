import {
    AppstoreOutlined,
    AuditOutlined,
    BarChartOutlined,
    CheckSquareOutlined,
    CrownOutlined,
    DollarOutlined,
    FileSearchOutlined,
    CreditCardOutlined,
    DashboardOutlined,
    IdcardOutlined,
    LogoutOutlined,
    MenuFoldOutlined,
    MenuUnfoldOutlined,
    NotificationOutlined,
    TeamOutlined,
    ThunderboltOutlined,
    TransactionOutlined,
    UserOutlined,
    WifiOutlined,
} from '@ant-design/icons';
import { Avatar, Button, Dropdown, Flex, Layout, Menu, Tag, Typography, type MenuProps } from 'antd';
import { useState } from 'react';
import { Outlet, useLocation, useNavigate } from 'react-router';
import type { Permission } from '../api/admin';
import { useServices, useSession } from '../context';
import { roleColor, roleLabel } from '../format';
import { useI18n, type MessageKey } from '../i18n';
import LangSwitch from './LangSwitch';
import StepUpDialog from './StepUpDialog';

interface Page {
    path: string;
    label: MessageKey;
    icon: React.ReactNode;
    /** Hidden without any of them: usability only, the backend checks every request. */
    perm?: Permission | Permission[];
}

export const pages: Page[] = [
    { path: '/', label: 'nav.dashboard', icon: <DashboardOutlined />, perm: 'members.view' },
    { path: '/members', label: 'nav.members', icon: <IdcardOutlined />, perm: 'members.view' },
    { path: '/ledger', label: 'nav.ledger', icon: <TransactionOutlined />, perm: 'members.view' },
    { path: '/bets', label: 'nav.bets', icon: <ThunderboltOutlined />, perm: 'members.view' },
    { path: '/payments', label: 'nav.payments', icon: <CreditCardOutlined />, perm: 'members.view' },
    { path: '/online', label: 'nav.online', icon: <WifiOutlined />, perm: 'members.view' },
    { path: '/approvals', label: 'nav.approvals', icon: <CheckSquareOutlined />, perm: ['wallet.adjust', 'wallet.bonus'] },
    { path: '/revenue', label: 'nav.revenue', icon: <BarChartOutlined />, perm: 'reports.view' },
    { path: '/top-players', label: 'nav.topPlayers', icon: <CrownOutlined />, perm: 'reports.view' },
    { path: '/payment-reports', label: 'nav.paymentReports', icon: <DollarOutlined />, perm: 'reports.view' },
    { path: '/reconciliation', label: 'nav.reconciliation', icon: <FileSearchOutlined />, perm: 'recon.manage' },
    { path: '/games', label: 'nav.games', icon: <AppstoreOutlined />, perm: 'catalog.manage' },
    { path: '/announcements', label: 'nav.announcements', icon: <NotificationOutlined />, perm: 'catalog.manage' },
    { path: '/admins', label: 'nav.admins', icon: <TeamOutlined />, perm: 'admins.manage' },
    { path: '/audit-logs', label: 'nav.auditLogs', icon: <AuditOutlined />, perm: 'audit.view' },
];

/** The signed-in frame: the menu of the pages the role may see, and the account menu. */
export default function Shell() {
    const { session } = useServices();
    const { t } = useI18n();
    const admin = useSession((s) => s.admin)!;
    const navigate = useNavigate();
    const location = useLocation();
    const [collapsed, setCollapsed] = useState(false);

    const visible = pages.filter((p) => !p.perm || [p.perm].flat().some((perm) => admin.permissions.includes(perm)));
    const selected = visible.filter((p) => p.path !== '/' && location.pathname.startsWith(p.path)).map((p) => p.path);
    const account: MenuProps['items'] = [
        { key: 'account', icon: <UserOutlined />, label: t('shell.account'), onClick: () => navigate('/account') },
        { type: 'divider' },
        {
            key: 'logout',
            icon: <LogoutOutlined />,
            label: t('shell.signOut'),
            danger: true,
            onClick: () => {
                // the next admin to sign in starts from the overview
                navigate('/', { replace: true });
                void session.logout();
            },
        },
    ];

    return (
        <Layout className="shell">
            <Layout.Sider collapsible collapsed={collapsed} trigger={null} width={220} breakpoint="lg" onBreakpoint={setCollapsed}>
                <Flex className="sider-brand" align="center" gap={10}>
                    <div className="brand-mark small">S</div>
                    {!collapsed && <span>{t('app.name')}</span>}
                </Flex>
                <Menu
                    theme="dark"
                    mode="inline"
                    selectedKeys={selected.length ? selected : location.pathname === '/' ? ['/'] : []}
                    items={visible.map((p) => ({ key: p.path, icon: p.icon, label: t(p.label) }))}
                    onClick={(e) => navigate(e.key)}
                    data-testid="nav"
                />
            </Layout.Sider>
            <Layout>
                <Layout.Header className="shell-header">
                    <Button
                        type="text"
                        icon={collapsed ? <MenuUnfoldOutlined /> : <MenuFoldOutlined />}
                        onClick={() => setCollapsed(!collapsed)}
                        aria-label={t('shell.toggleMenu')}
                    />
                    <Flex align="center" gap={12}>
                    <LangSwitch />
                    <Dropdown menu={{ items: account }} placement="bottomRight" trigger={['click']}>
                        <Flex align="center" gap={10} className="account" data-testid="account-menu">
                            <Avatar style={{ background: '#1677ff' }}>{admin.name.slice(0, 1).toUpperCase()}</Avatar>
                            <Flex vertical className="account-text">
                                <Typography.Text strong>{admin.name}</Typography.Text>
                                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                                    {admin.email}
                                </Typography.Text>
                            </Flex>
                            <Tag color={roleColor[admin.role]}>{t(roleLabel[admin.role])}</Tag>
                        </Flex>
                    </Dropdown>
                    </Flex>
                </Layout.Header>
                <Layout.Content className="shell-content">
                    <Outlet />
                </Layout.Content>
                <StepUpDialog />
            </Layout>
        </Layout>
    );
}
