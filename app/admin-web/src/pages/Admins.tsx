import { EditOutlined, PlusOutlined, ReloadOutlined, SafetyOutlined, StopOutlined, CheckOutlined } from '@ant-design/icons';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { App, Badge, Button, Card, Flex, Form, Input, Modal, Select, Space, Table, Tag, Tooltip, Typography } from 'antd';
import { useState } from 'react';
import type { Admin, AdminChange, NewAdmin, Role } from '../api/admin';
import { useServices, useSession } from '../context';
import { reasonRule } from '../dialogs';
import { dateTime, errorText, roleColor, roleLabel } from '../format';
import { useI18n, type Translate } from '../i18n';

const roles: Role[] = ['super_admin', 'finance', 'operator', 'viewer'];
const roleOptions = (t: Translate) => roles.map((r) => ({ value: r, label: t(roleLabel[r]) }));

/** A password that meets the policy, for the super admin to hand over. */
function generatePassword(): string {
    const chars = 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789';
    const bytes = crypto.getRandomValues(new Uint8Array(14));
    return Array.from(bytes, (b) => chars[b % chars.length]).join('') + '7a';
}

type Dialog =
    | { kind: 'create' }
    | { kind: 'edit'; admin: Admin }
    | { kind: 'status'; admin: Admin }
    | { kind: 'reset'; admin: Admin }
    | null;

/** Admin accounts (super admins): create, change role or status, reset 2FA. */
export default function Admins() {
    const { api } = useServices();
    const { t } = useI18n();
    const me = useSession((s) => s.admin)!;
    const queries = useQueryClient();
    const { message } = App.useApp();
    const [page, setPage] = useState({ page: 1, size: 20 });
    const [dialog, setDialog] = useState<Dialog>(null);
    const list = useQuery({ queryKey: ['admins', page], queryFn: () => api.admins(page.page, page.size) });

    const done = (text: string) => {
        message.success(text);
        setDialog(null);
        void queries.invalidateQueries({ queryKey: ['admins'] });
        void queries.invalidateQueries({ queryKey: ['audit'] });
    };

    const columns = [
        {
            title: t('admins.admin'),
            key: 'admin',
            render: (_: unknown, a: Admin) => (
                <Flex vertical>
                    <Typography.Text strong>
                        {a.name} {a.id === me.id && <Tag>{t('admins.you')}</Tag>}
                    </Typography.Text>
                    <Typography.Text type="secondary">{a.email}</Typography.Text>
                </Flex>
            ),
        },
        { title: t('admins.role'), dataIndex: 'role', render: (r: Role) => <Tag color={roleColor[r]}>{t(roleLabel[r])}</Tag> },
        {
            title: t('common.status'),
            dataIndex: 'status',
            render: (s: string) => <Badge className="nowrap" status={s === 'active' ? 'success' : 'default'} text={s === 'active' ? t('admins.active') : t('admins.disabled')} />,
        },
        {
            title: t('common.twoFA'),
            dataIndex: 'totp_enabled',
            render: (on: boolean) => (on ? <Tag color="green">{t('common.on')}</Tag> : <Tag color="gold">{t('admins.notSetUp')}</Tag>),
        },
        { title: t('common.lastSignIn'), dataIndex: 'last_login_at', render: (v: string | null) => <span className="nowrap">{dateTime(v)}</span> },
        { title: t('common.created'), dataIndex: 'created_at', render: (v: string) => <span className="nowrap">{dateTime(v)}</span> },
        {
            title: t('common.actions'),
            key: 'actions',
            render: (_: unknown, a: Admin) => {
                const self = a.id === me.id;
                return (
                    <Space size={4}>
                        <Tooltip title={t('common.edit')}>
                            <Button type="text" icon={<EditOutlined />} onClick={() => setDialog({ kind: 'edit', admin: a })} aria-label={t('admins.editTitle', { email: a.email })} />
                        </Tooltip>
                        <Tooltip title={self ? t('admins.notOwn') : t('member.resetTotp')}>
                            <Button type="text" icon={<SafetyOutlined />} disabled={self} onClick={() => setDialog({ kind: 'reset', admin: a })} aria-label={t('totp.title', { email: a.email })} />
                        </Tooltip>
                        <Tooltip title={self ? t('admins.notOwn') : a.status === 'active' ? t('admins.disable') : t('admins.enable')}>
                            <Button
                                type="text"
                                danger={a.status === 'active'}
                                icon={a.status === 'active' ? <StopOutlined /> : <CheckOutlined />}
                                disabled={self}
                                onClick={() => setDialog({ kind: 'status', admin: a })}
                                aria-label={t(a.status === 'active' ? 'admins.disableTitle' : 'admins.enableTitle', { email: a.email })}
                            />
                        </Tooltip>
                    </Space>
                );
            },
        },
    ];

    return (
        <Card
            title={t('nav.admins')}
            extra={
                <Space>
                    <Button icon={<ReloadOutlined />} onClick={() => void list.refetch()} aria-label={t('common.reload')} />
                    <Button type="primary" icon={<PlusOutlined />} onClick={() => setDialog({ kind: 'create' })}>
                        {t('admins.new')}
                    </Button>
                </Space>
            }
        >
            <Table<Admin>
                rowKey="id"
                columns={columns}
                dataSource={list.data?.items}
                loading={list.isLoading}
                scroll={{ x: 1000 }}
                pagination={{
                    current: page.page,
                    pageSize: page.size,
                    total: list.data?.page.total,
                    onChange: (p, s) => setPage({ page: p, size: s }),
                }}
                data-testid="admins-table"
            />
            {dialog?.kind === 'create' && <CreateDialog onClose={() => setDialog(null)} onDone={done} />}
            {dialog?.kind === 'edit' && <EditDialog admin={dialog.admin} self={dialog.admin.id === me.id} onClose={() => setDialog(null)} onDone={done} />}
            {dialog?.kind === 'status' && <StatusDialog admin={dialog.admin} onClose={() => setDialog(null)} onDone={done} />}
            {dialog?.kind === 'reset' && <ResetDialog admin={dialog.admin} onClose={() => setDialog(null)} onDone={done} />}
        </Card>
    );
}

interface DialogProps {
    onClose: () => void;
    onDone: (text: string) => void;
}

function CreateDialog({ onClose, onDone }: DialogProps) {
    const { api } = useServices();
    const { t } = useI18n();
    const [form] = Form.useForm<NewAdmin>();
    const create = useMutation({ mutationFn: (v: NewAdmin) => api.createAdmin(v) });
    return (
        <Modal
            open
            title={t('admins.new')}
            okText={t('common.create')}
            onOk={() => form.submit()}
            onCancel={onClose}
            confirmLoading={create.isPending}
            destroyOnHidden
        >
            <Typography.Paragraph type="secondary">
                {t('admins.createHint')}
            </Typography.Paragraph>
            {create.error && <Typography.Text type="danger">{errorText(t, create.error)}</Typography.Text>}
            <Form
                form={form}
                layout="vertical"
                initialValues={{ role: 'viewer', password: generatePassword() }}
                onFinish={(v) => create.mutate(v, { onSuccess: (a) => onDone(t('admins.created', { email: a.email })) })}
                requiredMark={false}
            >
                <Form.Item name="email" label={t('common.email')} rules={[{ required: true, type: 'email' }]}>
                    <Input autoFocus />
                </Form.Item>
                <Form.Item name="name" label={t('common.name')} rules={[{ required: true, min: 2, max: 32 }]}>
                    <Input />
                </Form.Item>
                <Form.Item name="role" label={t('admins.role')}>
                    <Select options={roleOptions(t)} />
                </Form.Item>
                <Form.Item name="password" label={t('admins.initialPassword')} rules={[{ required: true, min: 8, max: 128 }]}>
                    <Input
                        suffix={
                            <Button size="small" type="link" onClick={() => form.setFieldValue('password', generatePassword())}>
                                {t('admins.generate')}
                            </Button>
                        }
                    />
                </Form.Item>
                <Form.Item name="reason" label={t('common.reason')}>
                    <Input placeholder={t('common.optional')} />
                </Form.Item>
            </Form>
        </Modal>
    );
}

function EditDialog({ admin, self, onClose, onDone }: DialogProps & { admin: Admin; self: boolean }) {
    const { api } = useServices();
    const { t } = useI18n();
    const [form] = Form.useForm<AdminChange>();
    const update = useMutation({ mutationFn: (v: AdminChange) => api.updateAdmin(admin.id, v) });
    return (
        <Modal open title={t('admins.editTitle', { email: admin.email })} okText={t('common.save')} onOk={() => form.submit()} onCancel={onClose} confirmLoading={update.isPending}>
            {update.error && <Typography.Text type="danger">{errorText(t, update.error)}</Typography.Text>}
            <Form
                form={form}
                layout="vertical"
                initialValues={{ name: admin.name, role: admin.role }}
                onFinish={(v) => {
                    const change: AdminChange = { reason: v.reason };
                    if (v.name !== admin.name) change.name = v.name;
                    if (v.role !== admin.role) change.role = v.role;
                    update.mutate(change, { onSuccess: () => onDone(t('common.saved')) });
                }}
                requiredMark={false}
            >
                <Form.Item name="name" label={t('common.name')} rules={[{ required: true, min: 2, max: 32 }]}>
                    <Input />
                </Form.Item>
                <Form.Item name="role" label={t('admins.role')} extra={self ? t('admins.ownRole') : t('admins.roleHint')}>
                    <Select options={roleOptions(t)} disabled={self} />
                </Form.Item>
                <Form.Item name="reason" label={t('common.reason')} rules={reasonRule(t)}>
                    <Input />
                </Form.Item>
            </Form>
        </Modal>
    );
}

function StatusDialog({ admin, onClose, onDone }: DialogProps & { admin: Admin }) {
    const { api } = useServices();
    const { t } = useI18n();
    const disable = admin.status === 'active';
    const [form] = Form.useForm<{ reason: string }>();
    const update = useMutation({ mutationFn: (reason: string) => api.updateAdmin(admin.id, { status: disable ? 'disabled' : 'active', reason }) });
    return (
        <Modal
            open
            title={t(disable ? 'admins.disableTitle' : 'admins.enableTitle', { email: admin.email })}
            okText={disable ? t('admins.disable') : t('admins.enable')}
            okButtonProps={{ danger: disable }}
            onOk={() => form.submit()}
            onCancel={onClose}
            confirmLoading={update.isPending}
        >
            <Typography.Paragraph type="secondary">
                {disable ? t('admins.disableHint') : t('admins.enableHint')}
            </Typography.Paragraph>
            {update.error && <Typography.Text type="danger">{errorText(t, update.error)}</Typography.Text>}
            <Form form={form} layout="vertical" onFinish={(v) => update.mutate(v.reason, { onSuccess: () => onDone(disable ? t('admins.disabledMsg') : t('admins.enabledMsg')) })} requiredMark={false}>
                <Form.Item name="reason" label={t('common.reason')} rules={reasonRule(t)}>
                    <Input autoFocus />
                </Form.Item>
            </Form>
        </Modal>
    );
}

function ResetDialog({ admin, onClose, onDone }: DialogProps & { admin: Admin }) {
    const { api } = useServices();
    const { t } = useI18n();
    const [form] = Form.useForm<{ reason: string }>();
    const reset = useMutation({ mutationFn: (reason: string) => api.resetTotp(admin.id, reason) });
    return (
        <Modal
            open
            title={t('admins.resetTitle', { email: admin.email })}
            okText={t('member.resetTotp')}
            okButtonProps={{ danger: true }}
            onOk={() => form.submit()}
            onCancel={onClose}
            confirmLoading={reset.isPending}
        >
            <Typography.Paragraph type="secondary">
                {t('admins.resetHint')}
            </Typography.Paragraph>
            {reset.error && <Typography.Text type="danger">{errorText(t, reset.error)}</Typography.Text>}
            <Form form={form} layout="vertical" onFinish={(v) => reset.mutate(v.reason, { onSuccess: () => onDone(t('admins.resetDone')) })} requiredMark={false}>
                <Form.Item name="reason" label={t('common.reason')} rules={reasonRule(t)}>
                    <Input autoFocus />
                </Form.Item>
            </Form>
        </Modal>
    );
}
