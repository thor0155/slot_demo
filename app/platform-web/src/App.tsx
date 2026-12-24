// Routes. Signed-out visitors see the lobby, demo play and the sign-in
// pages; everything else needs a session. A session that ends (sign-out, or
// a refresh auth refused) sends the player back to the sign-in page.
import { AppstoreOutlined, CreditCardOutlined, GlobalOutlined, LoginOutlined, LogoutOutlined, UserAddOutlined, UserOutlined, WalletOutlined } from '@ant-design/icons';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Alert, Avatar, Button, Flex, Layout, Menu, Tooltip, Typography } from 'antd';
import { useEffect, useRef, useState, type ReactNode } from 'react';
import { Link, Navigate, Route, Routes, useLocation, useNavigate } from 'react-router';
import { useApp, useUser } from './context';
import { credits, dateTime } from './format';
import { useI18n, type Lang } from './i18n';
import Forgot from './pages/Forgot';
import Lobby from './pages/Lobby';
import Login from './pages/Login';
import Member from './pages/member/Member';
import Play from './pages/Play';
import Register from './pages/Register';

export default function App() {
    const user = useUser();
    const queries = useQueryClient();
    // Nothing of the last player stays cached once the session ends. Only
    // then: clearing on a visitor's first page would drop the showcase
    // query in flight.
    const wasSignedIn = useRef(!!user);
    useEffect(() => {
        if (!user && wasSignedIn.current) queries.clear();
        wasSignedIn.current = !!user;
    }, [user, queries]);

    if (!user) {
        return (
            <Routes>
                <Route path="/" element={<VisitorShell><Lobby /></VisitorShell>} />
                <Route path="/demo/:code" element={<VisitorShell><Play demo /></VisitorShell>} />
                <Route path="*" element={
                    <AuthShell>
                        <Routes>
                            <Route path="/login" element={<Login />} />
                            <Route path="/register" element={<Register />} />
                            <Route path="/forgot" element={<Forgot />} />
                            <Route path="*" element={<ToLogin />} />
                        </Routes>
                    </AuthShell>
                } />
            </Routes>
        );
    }
    return (
        <Shell>
            <Routes>
                <Route path="/" element={<Lobby />} />
                <Route path="/play/:code" element={<Play />} />
                <Route path="/demo/:code" element={<Play demo />} />
                <Route path="/member" element={<Navigate to="/member/profile" replace />} />
                <Route path="/member/:tab" element={<Member />} />
                <Route path="*" element={<SignedIn />} />
            </Routes>
        </Shell>
    );
}

/**
 * Where a page the signed-in routes do not have goes (the sign-in pages once
 * signed in): the lobby, or the page the sign-in asked for (afterSignIn).
 */
function SignedIn() {
    const { afterSignIn } = useApp();
    const [next] = useState(() => {
        const n = afterSignIn.current;
        afterSignIn.current = null;
        return n ?? '/';
    });
    return <Navigate to={next} replace />;
}

/** Sends a signed-out visitor to sign in; after a session ended, says so. */
function ToLogin() {
    const at = useLocation().pathname;
    const ended = at !== '/' && at !== '/login';
    return <Navigate to="/login" replace state={ended ? { expired: true } : undefined} />;
}

/**
 * Switches the language. A signed-in player's choice is also their account's,
 * so their mails follow it (docs/01-auth-service.md#email); a failure to save
 * it there leaves the mails as they were and is not worth an error.
 */
export function LangSwitch({ dark }: { dark?: boolean }) {
    const { t, lang, setLang } = useI18n();
    const { api } = useApp();
    const user = useUser();
    const choose = (l: Lang) => {
        setLang(l);
        if (user) api.auth.updateLang(l).catch(() => {});
    };
    return (
        <Button
            type="text"
            icon={<GlobalOutlined aria-hidden />}
            className={dark ? 'on-dark' : undefined}
            aria-label={t('lang.switch')}
            onClick={() => choose(lang === 'en' ? 'zh-TW' : 'en')}
        >
            {t('lang.switch')}
        </Button>
    );
}

/** The sign-in pages: a card on the brand's backdrop, and the way back to the games. */
function AuthShell({ children }: { children: ReactNode }) {
    const { t } = useI18n();
    return (
        <Flex vertical className="auth-page">
            <Flex justify="space-between" align="center">
                <Link to="/">
                    <AppstoreOutlined aria-hidden /> {t('nav.games')}
                </Link>
                <LangSwitch />
            </Flex>
            <Flex flex={1} align="center" justify="center">
                {children}
            </Flex>
            <Typography.Text type="secondary" className="footer">
                {t('app.virtual')}
            </Typography.Text>
        </Flex>
    );
}

/**
 * A visitor's frame (not signed in): the lobby and demo play under a header
 * that offers signing in and registering.
 */
function VisitorShell({ children }: { children: ReactNode }) {
    const { t } = useI18n();
    const navigate = useNavigate();
    return (
        <Layout className="shell">
            <Layout.Header className="header">
                <Link to="/" className="brand">
                    <div className="brand-mark small">S</div>
                    <span className="brand-name">{t('app.title')}</span>
                </Link>
                <Flex align="center" gap={8} className="header-right">
                    <LangSwitch dark />
                    <Button type="text" className="on-dark" icon={<LoginOutlined aria-hidden />} onClick={() => navigate('/login')}>
                        {t('nav.signin')}
                    </Button>
                    <Button type="primary" icon={<UserAddOutlined aria-hidden />} onClick={() => navigate('/register')}>
                        {t('nav.register')}
                    </Button>
                </Flex>
            </Layout.Header>
            <Layout.Content className="content">{children}</Layout.Content>
            <Layout.Footer className="footer">{t('app.virtual')}</Layout.Footer>
        </Layout>
    );
}

/** The signed-in frame: the header with the menu, the balance and the account. */
function Shell({ children }: { children: ReactNode }) {
    const { t, lang } = useI18n();
    const { api } = useApp();
    const user = useUser();
    const navigate = useNavigate();
    const at = useLocation().pathname;
    const wallet = useQuery({ queryKey: ['wallet'], queryFn: () => api.platform.wallet() });
    // a pending request to turn two-step verification off: on every page, as
    // whoever is signed in here may not have asked for it
    const me = useQuery({ queryKey: ['me'], queryFn: () => api.auth.me() });
    const resetDue = me.data?.totp_enabled ? me.data.totp_reset_due_at : undefined;
    async function signOut() {
        const token = api.session.refreshToken;
        api.session.clear();
        navigate('/login', { replace: true });
        await api.auth.logout(token).catch(() => undefined); // the session ends here either way
    }
    const selected = at === '/' || at.startsWith('/play') ? 'lobby' : at === '/member/topup' ? 'topup' : at.startsWith('/member') ? 'member' : '';
    const name = user?.nickname || user?.email || '';
    const paths: Record<string, string> = { lobby: '/', member: '/member/profile', topup: '/member/topup' };
    return (
        <Layout className="shell">
            <Layout.Header className="header">
                <Link to="/" className="brand">
                    <div className="brand-mark small">S</div>
                    <span className="brand-name">{t('app.title')}</span>
                </Link>
                <Menu
                    theme="dark"
                    mode="horizontal"
                    selectedKeys={[selected]}
                    className="nav"
                    // the whole item leads to its page; a click on the link itself is left to the link,
                    // so ctrl-click still opens a new tab and history gets one entry
                    onClick={(e) => {
                        if (!(e.domEvent.target as Element).closest('a')) navigate(paths[e.key]);
                    }}
                    items={[
                        { key: 'lobby', icon: <AppstoreOutlined aria-hidden />, label: <Link to={paths.lobby}>{t('nav.lobby')}</Link> },
                        { key: 'member', icon: <UserOutlined aria-hidden />, label: <Link to={paths.member}>{t('nav.member')}</Link> },
                        { key: 'topup', icon: <CreditCardOutlined aria-hidden />, label: <Link to={paths.topup}>{t('nav.topup')}</Link> },
                    ]}
                />
                <Flex align="center" gap={8} className="header-right">
                    <div className="balance-pill">
                        <WalletOutlined aria-hidden />
                        <span data-testid="balance">
                            {t('nav.balance')}: {wallet.data ? credits(wallet.data.balance) : '—'}
                        </span>
                    </div>
                    <LangSwitch dark />
                    <Tooltip title={user?.email}>
                        <Avatar className="avatar">{name.charAt(0).toUpperCase()}</Avatar>
                    </Tooltip>
                    <Button type="text" className="on-dark" icon={<LogoutOutlined aria-hidden />} onClick={signOut} aria-label={t('nav.signout')}>
                        {t('nav.signout')}
                    </Button>
                </Flex>
            </Layout.Header>
            {resetDue && at !== '/member/security' && (
                <Alert
                    banner
                    type="error"
                    data-testid="reset-banner"
                    title={t('nav.resetPending', { due: dateTime(resetDue, lang) })}
                    action={<Link to="/member/security">{t('nav.resetReview')}</Link>}
                />
            )}
            <Layout.Content className="content">{children}</Layout.Content>
            <Layout.Footer className="footer">{t('app.virtual')}</Layout.Footer>
        </Layout>
    );
}
