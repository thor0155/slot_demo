import { ArrowLeftOutlined, CheckOutlined, DisconnectOutlined, ReloadOutlined, StopOutlined, WalletOutlined } from '@ant-design/icons';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Alert, App, Button, Card, Col, Descriptions, Flex, Form, Input, InputNumber, Modal, Radio, Result, Row, Space, Statistic, Table, Tabs, Tag, Typography } from 'antd';
import { useState } from 'react';
import { useNavigate, useParams } from 'react-router';
import { isRequest, type AdjustKind, type LoginRecord, type MemberDetail as Detail } from '../api/admin';
import { useCan, useServices, useSession } from '../context';
import { lockWhile, newKey, reasonRule } from '../dialogs';
import { credits, dateTime, errorText, signedCredits } from '../format';
import KickDialog from './KickDialog';
import TotpResetDialog from './TotpResetDialog';
import { MemberStatusBadge } from './Members';
import { LedgerTable, PaymentsTable, RoundsTable } from './records';

/** One member: profile and sign-ins, wallet, ban, adjustments and their records. */
export default function MemberDetail() {
    const { id = '' } = useParams();
    const { api } = useServices();
    const navigate = useNavigate();
    const canBan = useCan('members.status');
    const canCorrect = useCan('wallet.adjust');
    const canBonus = useCan('wallet.bonus');
    const canAdjust = canCorrect || canBonus;
    const canKick = useCan('members.kick');
    const canResetTotp = useCan('members.totp_reset');
    const [dialog, setDialog] = useState<'status' | 'adjust' | 'kick' | 'totp' | null>(null);
    const member = useQuery({ queryKey: ['member', id], queryFn: () => api.member(id) });

    const back = (
        <Button type="text" icon={<ArrowLeftOutlined />} onClick={() => navigate('/members')}>
            Members
        </Button>
    );
    if (member.error) {
        return <Result status="warning" title="Cannot open this member" subTitle={errorText(member.error)} extra={back} />;
    }
    const m = member.data;
    const banned = m?.status === 'banned';

    return (
        <Flex vertical gap={16}>
            <Flex justify="space-between" align="center" wrap gap={8}>
                <Space>
                    {back}
                    <Typography.Title level={4} style={{ margin: 0 }}>
                        {m ? m.nickname || m.email : 'Member'}
                    </Typography.Title>
                    {m && <MemberStatusBadge status={m.status} />}
                </Space>
                <Space>
                    <Button icon={<ReloadOutlined />} onClick={() => void member.refetch()} aria-label="Reload" />
                    {canKick && m && m.status === 'active' && (
                        <Button icon={<DisconnectOutlined />} onClick={() => setDialog('kick')}>
                            Kick
                        </Button>
                    )}
                    {canBan && m && m.status !== 'pending' && (
                        <Button danger={!banned} icon={banned ? <CheckOutlined /> : <StopOutlined />} onClick={() => setDialog('status')}>
                            {banned ? 'Unban' : 'Ban'}
                        </Button>
                    )}
                </Space>
            </Flex>
            <Row gutter={[16, 16]}>
                <Col xs={24} xl={16}>
                    <Card title="Profile" loading={member.isLoading}>
                        {m && (
                            <Descriptions column={{ xs: 1, md: 2 }} size="small">
                                <Descriptions.Item label="Id">#{m.id}</Descriptions.Item>
                                <Descriptions.Item label="Email">{m.email}</Descriptions.Item>
                                <Descriptions.Item label="Nickname">{m.nickname || '—'}</Descriptions.Item>
                                <Descriptions.Item label="2FA">
                                    {m.totp_enabled ? <Tag color="green">On</Tag> : <Tag>Off</Tag>}
                                    {m.totp_enabled && canResetTotp && (
                                        <Button type="link" size="small" danger onClick={() => setDialog('totp')}>
                                            Reset 2FA
                                        </Button>
                                    )}
                                </Descriptions.Item>
                                <Descriptions.Item label="Joined">{dateTime(m.created_at)}</Descriptions.Item>
                                <Descriptions.Item label="Last sign-in">{dateTime(m.last_login_at)}</Descriptions.Item>
                                <Descriptions.Item label="Last IP">{m.last_login_ip || '—'}</Descriptions.Item>
                                <Descriptions.Item label="Failed sign-ins">
                                    {m.failed_login_count}
                                    {m.locked_until && new Date(m.locked_until) > new Date() && <Tag color="red" style={{ marginLeft: 8 }}>Locked until {dateTime(m.locked_until)}</Tag>}
                                </Descriptions.Item>
                            </Descriptions>
                        )}
                    </Card>
                </Col>
                <Col xs={24} xl={8}>
                    <Card title="Wallet" loading={member.isLoading} style={{ height: '100%' }}>
                        {m?.wallet ? (
                            <Flex vertical gap={12}>
                                <Statistic title="Balance (credits)" value={credits(m.wallet.balance)} prefix={<WalletOutlined />} data-testid="balance" />
                                <Typography.Text type="secondary">Updated {dateTime(m.wallet.updated_at)}</Typography.Text>
                                {canAdjust && (
                                    <Button type="primary" onClick={() => setDialog('adjust')}>
                                        {canCorrect ? 'Adjust balance' : 'Give a bonus'}
                                    </Button>
                                )}
                            </Flex>
                        ) : (
                            <Typography.Text type="secondary">No wallet until the member verifies the email.</Typography.Text>
                        )}
                    </Card>
                </Col>
            </Row>
            <Card>
                <Tabs
                    destroyOnHidden
                    items={[
                        { key: 'logins', label: 'Sign-ins', children: <Logins logins={m?.recent_logins ?? []} loading={member.isLoading} /> },
                        { key: 'ledger', label: 'Ledger', children: <LedgerTable userId={id} /> },
                        { key: 'bets', label: 'Bets', children: <RoundsTable userId={id} /> },
                        { key: 'payments', label: 'Top-ups', children: <PaymentsTable userId={id} /> },
                    ]}
                />
            </Card>
            {dialog === 'status' && m && <StatusDialog member={m} onClose={() => setDialog(null)} />}
            {dialog === 'kick' && m && <KickDialog member={m} onClose={() => setDialog(null)} />}
            {dialog === 'totp' && m && <TotpResetDialog member={m} onClose={() => setDialog(null)} />}
            {dialog === 'adjust' && m?.wallet && <AdjustDialog member={m} corrections={canCorrect} onClose={() => setDialog(null)} />}
        </Flex>
    );
}

// success, recovery_code and totp_reset are sign-ins; the last two are worth
// a look (the player lost the authenticator, or someone else has the codes,
// or the player's own TOTP reset came due and this sign-in had no second
// step).
const loginColor: Record<string, string> = { success: 'green', recovery_code: 'orange', totp_reset: 'orange' };

function Logins({ logins, loading }: { logins: LoginRecord[]; loading: boolean }) {
    const columns = [
        { title: 'Time', dataIndex: 'created_at', render: (v: string) => <span className="nowrap">{dateTime(v)}</span> },
        { title: 'Result', dataIndex: 'result', render: (r: string) => <Tag color={loginColor[r] ?? 'red'}>{r}</Tag> },
        { title: 'IP', dataIndex: 'ip' },
        { title: 'Device', dataIndex: 'user_agent', ellipsis: true },
    ];
    return (
        <>
            <Typography.Paragraph type="secondary">The latest 20 sign-in attempts.</Typography.Paragraph>
            <Table<LoginRecord> rowKey={(l) => l.created_at + l.ip} size="middle" columns={columns} dataSource={logins} loading={loading} pagination={false} scroll={{ x: 700 }} />
        </>
    );
}

/** After a change: the member, the records and the audit log are stale. */
function useRefresh(id: string) {
    const queries = useQueryClient();
    return () => {
        for (const key of ['member', 'members', 'ledger', 'audit']) void queries.invalidateQueries({ queryKey: key === 'member' ? [key, id] : [key] });
    };
}


function StatusDialog({ member, onClose }: { member: Detail; onClose: () => void }) {
    const { api } = useServices();
    const { message } = App.useApp();
    const refresh = useRefresh(member.id);
    const ban = member.status !== 'banned';
    // the message and the refresh are the mutation's own: they run even if
    // the dialog is gone by the time the answer comes
    const change = useMutation({
        mutationFn: (reason: string) => api.setMemberStatus(member.id, ban ? 'banned' : 'active', reason),
        onSuccess: () => {
            message.success(`${member.email} ${ban ? 'banned' : 'unbanned'}`);
            refresh();
        },
    });
    const [form] = Form.useForm<{ reason: string }>();
    return (
        <Modal
            open
            title={`${ban ? 'Ban' : 'Unban'} ${member.email}`}
            okText={ban ? 'Ban' : 'Unban'}
            okButtonProps={{ danger: ban }}
            onOk={() => form.submit()}
            {...lockWhile(change.isPending, onClose)}
        >
            <Typography.Paragraph type="secondary">
                {ban ? 'The member is signed out everywhere and their game sessions end at once; they cannot sign in until unbanned.' : 'The member can sign in again.'}
            </Typography.Paragraph>
            {change.error && <Alert type="error" showIcon title={errorText(change.error)} style={{ marginBottom: 12 }} />}
            <Form
                form={form}
                layout="vertical"
                requiredMark={false}
                onFinish={(v) =>
                    change.mutate(v.reason.trim(), { onSuccess: onClose })
                }
            >
                <Form.Item name="reason" label="Reason" rules={reasonRule}>
                    <Input.TextArea rows={2} maxLength={255} autoFocus />
                </Form.Item>
            </Form>
        </Modal>
    );
}

interface AdjustForm {
    kind: AdjustKind;
    direction: 'credit' | 'debit';
    amount: number;
    reason: string;
}

interface AdjustReview {
    kind: AdjustKind;
    cents: number;
    reason: string;
}

/**
 * Give a bonus, or credit or debit a wallet as a correction, in two steps: the form, then a confirmation of
 * the change and the balance it leaves. One key per dialog: a retry after
 * an unknown outcome (a timeout) is applied once. Without corrections
 * (finance) the dialog gives bonuses only. Over the approval threshold the
 * adjustment is sent for approval: another admin moves the money.
 */
function AdjustDialog({ member, corrections, onClose }: { member: Detail; corrections: boolean; onClose: () => void }) {
    const { api } = useServices();
    const { message } = App.useApp();
    const refresh = useRefresh(member.id);
    const queries = useQueryClient();
    // the backend's limit (config adjustLimit), which it enforces anyway
    const limit = useSession((s) => s.admin?.adjust_limit ?? null);
    const threshold = useSession((s) => s.admin?.approval_threshold ?? null);
    const [key] = useState(newKey);
    const [form] = Form.useForm<AdjustForm>();
    const [review, setReview] = useState<AdjustReview | null>(null);
    // as in StatusDialog: the message and the refresh run whatever happens
    // to the dialog, though it cannot be closed while the call is out
    const adjust = useMutation({
        mutationFn: (r: AdjustReview) => api.adjustWallet(member.id, { kind: r.kind, amount: r.cents, reason: r.reason, idempotency_key: key }),
        onSuccess: (e) => {
            if (isRequest(e)) {
                message.info(`Sent for approval: ${signedCredits(e.amount)} credits wait for another admin`);
                void queries.invalidateQueries({ queryKey: ['approvals'] });
                return;
            }
            message.success(`${signedCredits(e.amount)} credits: balance ${credits(e.balance_after)}`);
            refresh();
        },
    });
    const balance = member.wallet!.balance;
    const waits = !!review && threshold !== null && Math.abs(review.cents) > threshold * 100;

    const confirm = () => review && adjust.mutate(review, { onSuccess: onClose });

    return (
        <Modal
            open
            title={corrections ? `Adjust the balance of ${member.email}` : `Give ${member.email} a bonus`}
            okText={review ? (waits ? 'Send for approval' : 'Confirm adjustment') : 'Review'}
            okButtonProps={{ danger: !!review && review.cents < 0 }}
            cancelText={review ? 'Back' : 'Cancel'}
            onOk={() => (review ? confirm() : form.submit())}
            {...lockWhile(adjust.isPending, () => (review ? setReview(null) : onClose()))}
        >
            {adjust.error && <Alert type="error" showIcon title={errorText(adjust.error)} style={{ marginBottom: 12 }} />}
            {review ? (
                <Flex vertical gap={12} data-testid="adjust-review">
                    <Descriptions column={1} size="small" bordered>
                        <Descriptions.Item label="Member">
                            {member.email} (#{member.id})
                        </Descriptions.Item>
                        <Descriptions.Item label="Kind">{review.kind === 'bonus' ? 'Bonus' : 'Correction'}</Descriptions.Item>
                        <Descriptions.Item label="Change">
                            <Typography.Text strong type={review.cents > 0 ? 'success' : 'danger'}>
                                {signedCredits(review.cents)} credits
                            </Typography.Text>
                        </Descriptions.Item>
                        <Descriptions.Item label="Balance">
                            {credits(balance)} → <Typography.Text strong>{credits(balance + review.cents)}</Typography.Text>
                        </Descriptions.Item>
                        <Descriptions.Item label="Reason">{review.reason}</Descriptions.Item>
                    </Descriptions>
                    {waits ? (
                        <Alert
                            type="warning"
                            showIcon
                            data-testid="adjust-approval"
                            title={`Over ${threshold!.toLocaleString('en-US')} credits: another admin approves it before the money moves.`}
                            description="The request waits on the Approvals page; it goes to the audit log under your name."
                        />
                    ) : (
                        <Typography.Text type="secondary">The adjustment goes to the ledger and the audit log under your name.</Typography.Text>
                    )}
                </Flex>
            ) : (
                <Form
                    form={form}
                    layout="vertical"
                    requiredMark={false}
                    initialValues={{ kind: 'bonus', direction: 'credit' }}
                    onFinish={(v) => {
                        // without the kind field (bonuses only) a bonus
                        const kind = v.kind ?? 'bonus';
                        const debit = kind === 'correction' && v.direction === 'debit';
                        const cents = Math.round(v.amount * 100) * (debit ? -1 : 1);
                        adjust.reset();
                        setReview({ kind, cents, reason: v.reason.trim() });
                    }}
                >
                    {corrections ? (
                        <Form.Item name="kind" label="Kind" extra="A bonus is a gift to the player and counts against NGR; a correction fixes a mistake.">
                            <Radio.Group
                                optionType="button"
                                buttonStyle="solid"
                                options={[
                                    { value: 'bonus', label: 'Bonus' },
                                    { value: 'correction', label: 'Correction' },
                                ]}
                            />
                        </Form.Item>
                    ) : (
                        <Typography.Paragraph type="secondary">A bonus is a gift to the player and counts against NGR.</Typography.Paragraph>
                    )}
                    <Form.Item noStyle dependencies={['kind']}>
                        {({ getFieldValue }) =>
                            getFieldValue('kind') === 'correction' && (
                                <Form.Item name="direction" label="Direction">
                                    <Radio.Group
                                        optionType="button"
                                        buttonStyle="solid"
                                        options={[
                                            { value: 'credit', label: 'Credit (add)' },
                                            { value: 'debit', label: 'Debit (deduct)' },
                                        ]}
                                    />
                                </Form.Item>
                            )
                        }
                    </Form.Item>
                    <Form.Item
                        name="amount"
                        label="Credits"
                        dependencies={['kind', 'direction']}
                        extra={limit === null ? undefined : `Up to ${limit.toLocaleString('en-US')} credits per adjustment.`}
                        rules={[
                            { required: true, message: 'Enter an amount' },
                            { type: 'number', min: 0.01, message: 'At least 0.01' },
                            ...(limit === null ? [] : [{ type: 'number' as const, max: limit, message: `At most ${limit.toLocaleString('en-US')} credits` }]),
                            ({ getFieldValue }) => ({
                                validator: (_, v: number) =>
                                    getFieldValue('kind') === 'correction' && getFieldValue('direction') === 'debit' && v * 100 > balance
                                        ? Promise.reject(new Error(`The balance is ${credits(balance)}`))
                                        : Promise.resolve(),
                            }),
                        ]}
                    >
                        <InputNumber precision={2} min={0} style={{ width: '100%' }} autoFocus />
                    </Form.Item>
                    <Form.Item name="reason" label="Reason" rules={reasonRule}>
                        <Input.TextArea rows={2} maxLength={255} />
                    </Form.Item>
                </Form>
            )}
        </Modal>
    );
}
