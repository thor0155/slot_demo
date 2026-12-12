// Routes. Signed-out visitors see the sign-in pages; everything else needs
// a session. A session that ends (sign-out, or a refresh auth refused) sends
// the player back to the sign-in page.
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useEffect, type ReactNode } from 'react';
import { Link, Navigate, NavLink, Route, Routes, useLocation, useNavigate } from 'react-router';
import { useApp, useUser } from './context';
import { credits } from './format';
import { useI18n } from './i18n';
import Forgot from './pages/Forgot';
import Lobby from './pages/Lobby';
import Login from './pages/Login';
import Member from './pages/member/Member';
import Play from './pages/Play';
import Register from './pages/Register';

export default function App() {
    const user = useUser();
    const queries = useQueryClient();
    useEffect(() => {
        if (!user) queries.clear(); // nothing of the last player stays cached
    }, [user, queries]);

    if (!user) {
        return (
            <Shell>
                <Routes>
                    <Route path="/login" element={<Login />} />
                    <Route path="/register" element={<Register />} />
                    <Route path="/forgot" element={<Forgot />} />
                    <Route path="*" element={<ToLogin />} />
                </Routes>
            </Shell>
        );
    }
    return (
        <Shell header={<Header />}>
            <Routes>
                <Route path="/" element={<Lobby />} />
                <Route path="/play/:code" element={<Play />} />
                <Route path="/member" element={<Navigate to="/member/profile" replace />} />
                <Route path="/member/:tab" element={<Member />} />
                <Route path="*" element={<Navigate to="/" replace />} />
            </Routes>
        </Shell>
    );
}

/** Sends a signed-out visitor to sign in; after a session ended, says so. */
function ToLogin() {
    const at = useLocation().pathname;
    const ended = at !== '/' && at !== '/login';
    return <Navigate to="/login" replace state={ended ? { expired: true } : undefined} />;
}

function Shell({ header, children }: { header?: ReactNode; children: ReactNode }) {
    const { t, lang, setLang } = useI18n();
    return (
        <div className="shell">
            <div className="topbar">
                <Link to="/" className="brand">
                    {t('app.title')}
                </Link>
                {header}
                <button type="button" className="link" onClick={() => setLang(lang === 'en' ? 'zh-TW' : 'en')}>
                    {t('lang.switch')}
                </button>
            </div>
            <main>{children}</main>
            <footer>{t('app.virtual')}</footer>
        </div>
    );
}

function Header() {
    const { t } = useI18n();
    const { api } = useApp();
    const navigate = useNavigate();
    const wallet = useQuery({ queryKey: ['wallet'], queryFn: () => api.platform.wallet() });
    async function signOut() {
        const token = api.session.refreshToken;
        api.session.clear();
        navigate('/login', { replace: true });
        await api.auth.logout(token).catch(() => undefined); // the session ends here either way
    }
    return (
        <nav className="nav">
            <NavLink to="/" end>
                {t('nav.lobby')}
            </NavLink>
            <NavLink to="/member/profile">{t('nav.member')}</NavLink>
            <NavLink to="/member/topup">{t('nav.topup')}</NavLink>
            <span className="balance" data-testid="balance">
                {t('nav.balance')}: {wallet.data ? credits(wallet.data.balance) : '—'}
            </span>
            <button type="button" className="link" onClick={signOut}>
                {t('nav.signout')}
            </button>
        </nav>
    );
}
