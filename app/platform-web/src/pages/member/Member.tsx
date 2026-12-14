import { Card, Tabs } from 'antd';
import { Navigate, useNavigate, useParams } from 'react-router';
import { useI18n, type MessageKey } from '../../i18n';
import Bets from './Bets';
import Limits from './Limits';
import Profile from './Profile';
import Security from './Security';
import TopUp from './TopUp';
import WalletHistory from './WalletHistory';

const tabs: { id: string; label: MessageKey; view: () => React.JSX.Element }[] = [
    { id: 'profile', label: 'member.profile', view: Profile },
    { id: 'security', label: 'member.security', view: Security },
    { id: 'wallet', label: 'member.wallet', view: WalletHistory },
    { id: 'bets', label: 'member.bets', view: Bets },
    { id: 'topup', label: 'member.topup', view: TopUp },
    { id: 'limits', label: 'member.limits', view: Limits },
];

/** The member center: a tab per page, each with its own URL. */
export default function Member() {
    const { t } = useI18n();
    const { tab } = useParams();
    const navigate = useNavigate();
    const current = tabs.find((x) => x.id === tab);
    if (!current) return <Navigate to="/member/profile" replace />;
    const View = current.view;
    return (
        <Card>
            <Tabs
                activeKey={current.id}
                onChange={(id) => navigate(`/member/${id}`)}
                items={tabs.map((x) => ({ key: x.id, label: t(x.label) }))}
            />
            <View />
        </Card>
    );
}
