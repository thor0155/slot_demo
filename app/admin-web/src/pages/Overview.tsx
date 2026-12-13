import { CheckCircleTwoTone, ClockCircleOutlined } from '@ant-design/icons';
import { Card, Col, Descriptions, List, Row, Tag, Typography } from 'antd';
import { useSession } from '../context';
import { dateTime, roleColor, roleLabel } from '../format';

const coming = [
    { phase: '5.2', title: 'Operations', text: 'Members, wallets and adjustments, bets and ledger, top-up orders, catalog, live dashboard' },
    { phase: '5.3', title: 'Gaming reports', text: 'Daily bets, wins, GGR, bonuses and NGR' },
    { phase: '5.4', title: 'Payment reports', text: 'Cash reports and reconciliation' },
    { phase: '5.5', title: 'Finance pages', text: 'Revenue, top players, payments, reconciliation, the finance role' },
];

export default function Overview() {
    const admin = useSession((s) => s.admin)!;
    return (
        <>
            <Typography.Title level={3}>Welcome, {admin.name}</Typography.Title>
            <Row gutter={[16, 16]}>
                <Col xs={24} lg={12}>
                    <Card title="Your account">
                        <Descriptions column={1} size="small">
                            <Descriptions.Item label="Email">{admin.email}</Descriptions.Item>
                            <Descriptions.Item label="Role">
                                <Tag color={roleColor[admin.role]}>{roleLabel[admin.role]}</Tag>
                            </Descriptions.Item>
                            <Descriptions.Item label="Two-factor">
                                <CheckCircleTwoTone twoToneColor="#52c41a" /> On
                            </Descriptions.Item>
                            <Descriptions.Item label="Last sign-in">{dateTime(admin.last_login_at)}</Descriptions.Item>
                            <Descriptions.Item label="Permissions">
                                {admin.permissions.length ? admin.permissions.map((p) => <Tag key={p}>{p}</Tag>) : <Typography.Text type="secondary">Read only</Typography.Text>}
                            </Descriptions.Item>
                        </Descriptions>
                    </Card>
                </Col>
                <Col xs={24} lg={12}>
                    <Card title="Coming next">
                        <List
                            dataSource={coming}
                            renderItem={(c) => (
                                <List.Item>
                                    <List.Item.Meta
                                        avatar={<ClockCircleOutlined style={{ fontSize: 18, color: '#8c8c8c' }} />}
                                        title={`${c.phase} ${c.title}`}
                                        description={c.text}
                                    />
                                </List.Item>
                            )}
                        />
                    </Card>
                </Col>
            </Row>
        </>
    );
}
