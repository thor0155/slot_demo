import { ArrowLeftOutlined, CheckOutlined, ReloadOutlined, StopOutlined, WalletOutlined } from '@ant-design/icons';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Alert, App, Button, Card, Col, Descriptions, Flex, Form, Input, InputNumber, Modal, Radio, Result, Row, Space, Statistic, Table, Tabs, Tag, Typography } from 'antd';
import { useState } from 'react';
import { useNavigate, useParams } from 'react-router';
import type { LoginRecord, MemberDetail as Detail } from '../api/admin';
import { useCan, useServices, useSession } from '../context';
import { credits, dateTime, errorText, signedCredits } from '../format';
import { MemberStatusBadge } from './Members';
import { LedgerTable, PaymentsTable, RoundsTable } from './records';

/**
 * An idempotency key: 32 hex characters. crypto.randomUUID needs a secure
 * context (HTTPS or localhost), and the compose stack serves the back office
 * over plain HTTP, also to other machines; getRandomValues works everywhere.
 */
export function newKey(): string {
    return Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) => b.toString(16).padStart(2, '0')).join('');
}

/** One member: profile and sign-ins, wallet, ban, adjustments and their records. */
export default function MemberDetail() {
    const { id = '' } = useParams();
    const { api } = useServices();
    const navigate = useNavigate();
    const canBan = useCan('members.status');
    const canAdjust = useCan('wallet.adjust');
    const [dialog, setDialog] = useState<'status' | 'adjust' | null>(null);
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
                                <Descriptions.Item label="2FA">{m.totp_enabled ? <Tag color="green">On</Tag> : <Tag>Off</Tag>}</Descriptions.Item>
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
                                        Adjust balance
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
            {dialog === 'adjust' && m?.wallet && <AdjustDialog member={m} onClose={() => setDialog(null)} />}
        </Flex>
    );
}

function Logins({ logins, loading }: { logins: LoginRecord[]; loading: boolean }) {
    const columns = [
        { title: 'Time', dataIndex: 'created_at', render: (v: string) => <span className="nowrap">{dateTime(v)}</span> },
        { title: 'Result', dataIndex: 'result', render: (r: string) => <Tag color={r === 'success' ? 'green' : 'red'}>{r}</Tag> },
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

/**
 * The closing props of a dialog whose change is on its way: Cancel or Back,
 * the X, Esc and the mask do nothing until the answer comes. Closed early,
 * an adjustment's success would go unseen and its retry would come from a
 * new dialog with a new key: applied twice.
 */
function lockWhile(pending: boolean, onCancel: () => void) {
    return {
        onCancel: () => {
            if (!pending) onCancel();
        },
        confirmLoading: pending,
        cancelButtonProps: { disabled: pending },
        closable: !pending,
        keyboard: !pending,
        maskClosable: false,
    };
}

const reasonRule = [{ required: true, whitespace: true, message: 'Give a reason: it goes to the audit log' }];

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
                {ban ? 'The member is signed out everywhere at once and cannot sign in until unbanned.' : 'The member can sign in again.'}
            </Typography.Paragraph>
            {change.error && <Alert type="error" showIcon message={errorText(change.error)} style={{ marginBottom: 12 }} />}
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
    direction: 'credit' | 'debit';
    amount: number;
    reason: string;
}

/**
 * Credit or debit a wallet in two steps: the form, then a confirmation of
 * the change and the balance it leaves. One key per dialog: a retry after
 * an unknown outcome (a timeout) is applied once.
 */
function AdjustDialog({ member, onClose }: { member: Detail; onClose: () => void }) {
    const { api } = useServices();
    const { message } = App.useApp();
    const refresh = useRefresh(member.id);
    // the backend's limit (config adjustLimit), which it enforces anyway
    const limit = useSession((s) => s.admin?.adjust_limit ?? null);
    const [key] = useState(newKey);
    const [form] = Form.useForm<AdjustForm>();
    const [review, setReview] = useState<{ cents: number; reason: string } | null>(null);
    // as in StatusDialog: the message and the refresh run whatever happens
    // to the dialog, though it cannot be closed while the call is out
    const adjust = useMutation({
        mutationFn: (r: { cents: number; reason: string }) => api.adjustWallet(member.id, { amount: r.cents, reason: r.reason, idempotency_key: key }),
        onSuccess: (e) => {
            message.success(`${signedCredits(e.amount)} credits: balance ${credits(e.balance_after)}`);
            refresh();
        },
    });
    const balance = member.wallet!.balance;

    const confirm = () => review && adjust.mutate(review, { onSuccess: onClose });

    return (
        <Modal
            open
            title={`Adjust the balance of ${member.email}`}
            okText={review ? 'Confirm adjustment' : 'Review'}
            okButtonProps={{ danger: !!review && review.cents < 0 }}
            cancelText={review ? 'Back' : 'Cancel'}
            onOk={() => (review ? confirm() : form.submit())}
            {...lockWhile(adjust.isPending, () => (review ? setReview(null) : onClose()))}
        >
            {adjust.error && <Alert type="error" showIcon message={errorText(adjust.error)} style={{ marginBottom: 12 }} />}
            {review ? (
                <Flex vertical gap={12} data-testid="adjust-review">
                    <Descriptions column={1} size="small" bordered>
                        <Descriptions.Item label="Member">
                            {member.email} (#{member.id})
                        </Descriptions.Item>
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
                    <Typography.Text type="secondary">The adjustment goes to the ledger and the audit log under your name.</Typography.Text>
                </Flex>
            ) : (
                <Form
                    form={form}
                    layout="vertical"
                    requiredMark={false}
                    initialValues={{ direction: 'credit' }}
                    onFinish={(v) => {
                        const cents = Math.round(v.amount * 100) * (v.direction === 'debit' ? -1 : 1);
                        adjust.reset();
                        setReview({ cents, reason: v.reason.trim() });
                    }}
                >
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
                    <Form.Item
                        name="amount"
                        label="Credits"
                        dependencies={['direction']}
                        extra={limit === null ? undefined : `Up to ${limit.toLocaleString('en-US')} credits per adjustment.`}
                        rules={[
                            { required: true, message: 'Enter an amount' },
                            { type: 'number', min: 0.01, message: 'At least 0.01' },
                            ...(limit === null ? [] : [{ type: 'number' as const, max: limit, message: `At most ${limit.toLocaleString('en-US')} credits` }]),
                            ({ getFieldValue }) => ({
                                validator: (_, v: number) =>
                                    getFieldValue('direction') === 'debit' && v * 100 > balance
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
