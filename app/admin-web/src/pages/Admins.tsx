import { EditOutlined, PlusOutlined, ReloadOutlined, SafetyOutlined, StopOutlined, CheckOutlined } from '@ant-design/icons';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { App, Badge, Button, Card, Flex, Form, Input, Modal, Select, Space, Table, Tag, Tooltip, Typography } from 'antd';
import { useState } from 'react';
import type { Admin, AdminChange, NewAdmin, Role } from '../api/admin';
import { useServices, useSession } from '../context';
import { dateTime, errorText, roleColor, roleLabel } from '../format';

const roles: Role[] = ['super_admin', 'finance', 'operator', 'viewer'];
const roleOptions = roles.map((r) => ({ value: r, label: roleLabel[r] }));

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
            title: 'Admin',
            key: 'admin',
            render: (_: unknown, a: Admin) => (
                <Flex vertical>
                    <Typography.Text strong>
                        {a.name} {a.id === me.id && <Tag>You</Tag>}
                    </Typography.Text>
                    <Typography.Text type="secondary">{a.email}</Typography.Text>
                </Flex>
            ),
        },
        { title: 'Role', dataIndex: 'role', render: (r: Role) => <Tag color={roleColor[r]}>{roleLabel[r]}</Tag> },
        {
            title: 'Status',
            dataIndex: 'status',
            render: (s: string) => <Badge className="nowrap" status={s === 'active' ? 'success' : 'default'} text={s === 'active' ? 'Active' : 'Disabled'} />,
        },
        {
            title: '2FA',
            dataIndex: 'totp_enabled',
            render: (on: boolean) => (on ? <Tag color="green">On</Tag> : <Tag color="gold">Not set up</Tag>),
        },
        { title: 'Last sign-in', dataIndex: 'last_login_at', render: (v: string | null) => <span className="nowrap">{dateTime(v)}</span> },
        { title: 'Created', dataIndex: 'created_at', render: (v: string) => <span className="nowrap">{dateTime(v)}</span> },
        {
            title: 'Actions',
            key: 'actions',
            render: (_: unknown, a: Admin) => {
                const self = a.id === me.id;
                return (
                    <Space size={4}>
                        <Tooltip title="Edit">
                            <Button type="text" icon={<EditOutlined />} onClick={() => setDialog({ kind: 'edit', admin: a })} aria-label={`Edit ${a.email}`} />
                        </Tooltip>
                        <Tooltip title={self ? 'Not your own' : 'Reset 2FA'}>
                            <Button type="text" icon={<SafetyOutlined />} disabled={self} onClick={() => setDialog({ kind: 'reset', admin: a })} aria-label={`Reset 2FA of ${a.email}`} />
                        </Tooltip>
                        <Tooltip title={self ? 'Not your own' : a.status === 'active' ? 'Disable' : 'Enable'}>
                            <Button
                                type="text"
                                danger={a.status === 'active'}
                                icon={a.status === 'active' ? <StopOutlined /> : <CheckOutlined />}
                                disabled={self}
                                onClick={() => setDialog({ kind: 'status', admin: a })}
                                aria-label={`${a.status === 'active' ? 'Disable' : 'Enable'} ${a.email}`}
                            />
                        </Tooltip>
                    </Space>
                );
            },
        },
    ];

    return (
        <Card
            title="Admins"
            extra={
                <Space>
                    <Button icon={<ReloadOutlined />} onClick={() => void list.refetch()} aria-label="Reload" />
                    <Button type="primary" icon={<PlusOutlined />} onClick={() => setDialog({ kind: 'create' })}>
                        New admin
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

const reasonRule = [{ required: true, whitespace: true, message: 'Give a reason: it goes to the audit log' }];

function CreateDialog({ onClose, onDone }: DialogProps) {
    const { api } = useServices();
    const [form] = Form.useForm<NewAdmin>();
    const create = useMutation({ mutationFn: (v: NewAdmin) => api.createAdmin(v) });
    return (
        <Modal
            open
            title="New admin"
            okText="Create"
            onOk={() => form.submit()}
            onCancel={onClose}
            confirmLoading={create.isPending}
            destroyOnHidden
        >
            <Typography.Paragraph type="secondary">
                Hand the password over safely. The admin sets up two-factor authentication on the first sign-in.
            </Typography.Paragraph>
            {create.error && <Typography.Text type="danger">{errorText(create.error)}</Typography.Text>}
            <Form
                form={form}
                layout="vertical"
                initialValues={{ role: 'viewer', password: generatePassword() }}
                onFinish={(v) => create.mutate(v, { onSuccess: (a) => onDone(`${a.email} created`) })}
                requiredMark={false}
            >
                <Form.Item name="email" label="Email" rules={[{ required: true, type: 'email' }]}>
                    <Input autoFocus />
                </Form.Item>
                <Form.Item name="name" label="Name" rules={[{ required: true, min: 2, max: 32 }]}>
                    <Input />
                </Form.Item>
                <Form.Item name="role" label="Role">
                    <Select options={roleOptions} />
                </Form.Item>
                <Form.Item name="password" label="Initial password" rules={[{ required: true, min: 8, max: 128 }]}>
                    <Input
                        suffix={
                            <Button size="small" type="link" onClick={() => form.setFieldValue('password', generatePassword())}>
                                Generate
                            </Button>
                        }
                    />
                </Form.Item>
                <Form.Item name="reason" label="Reason">
                    <Input placeholder="Optional" />
                </Form.Item>
            </Form>
        </Modal>
    );
}

function EditDialog({ admin, self, onClose, onDone }: DialogProps & { admin: Admin; self: boolean }) {
    const { api } = useServices();
    const [form] = Form.useForm<AdminChange>();
    const update = useMutation({ mutationFn: (v: AdminChange) => api.updateAdmin(admin.id, v) });
    return (
        <Modal open title={`Edit ${admin.email}`} okText="Save" onOk={() => form.submit()} onCancel={onClose} confirmLoading={update.isPending}>
            {update.error && <Typography.Text type="danger">{errorText(update.error)}</Typography.Text>}
            <Form
                form={form}
                layout="vertical"
                initialValues={{ name: admin.name, role: admin.role }}
                onFinish={(v) => {
                    const change: AdminChange = { reason: v.reason };
                    if (v.name !== admin.name) change.name = v.name;
                    if (v.role !== admin.role) change.role = v.role;
                    update.mutate(change, { onSuccess: () => onDone('Saved') });
                }}
                requiredMark={false}
            >
                <Form.Item name="name" label="Name" rules={[{ required: true, min: 2, max: 32 }]}>
                    <Input />
                </Form.Item>
                <Form.Item name="role" label="Role" extra={self ? 'You cannot change your own role.' : 'A new role ends their current sessions.'}>
                    <Select options={roleOptions} disabled={self} />
                </Form.Item>
                <Form.Item name="reason" label="Reason" rules={reasonRule}>
                    <Input />
                </Form.Item>
            </Form>
        </Modal>
    );
}

function StatusDialog({ admin, onClose, onDone }: DialogProps & { admin: Admin }) {
    const { api } = useServices();
    const disable = admin.status === 'active';
    const [form] = Form.useForm<{ reason: string }>();
    const update = useMutation({ mutationFn: (reason: string) => api.updateAdmin(admin.id, { status: disable ? 'disabled' : 'active', reason }) });
    return (
        <Modal
            open
            title={`${disable ? 'Disable' : 'Enable'} ${admin.email}?`}
            okText={disable ? 'Disable' : 'Enable'}
            okButtonProps={{ danger: disable }}
            onOk={() => form.submit()}
            onCancel={onClose}
            confirmLoading={update.isPending}
        >
            <Typography.Paragraph type="secondary">
                {disable ? 'They are signed out at once and cannot sign in until enabled again.' : 'They can sign in again.'}
            </Typography.Paragraph>
            {update.error && <Typography.Text type="danger">{errorText(update.error)}</Typography.Text>}
            <Form form={form} layout="vertical" onFinish={(v) => update.mutate(v.reason, { onSuccess: () => onDone(disable ? 'Disabled' : 'Enabled') })} requiredMark={false}>
                <Form.Item name="reason" label="Reason" rules={reasonRule}>
                    <Input autoFocus />
                </Form.Item>
            </Form>
        </Modal>
    );
}

function ResetDialog({ admin, onClose, onDone }: DialogProps & { admin: Admin }) {
    const { api } = useServices();
    const [form] = Form.useForm<{ reason: string }>();
    const reset = useMutation({ mutationFn: (reason: string) => api.resetTotp(admin.id, reason) });
    return (
        <Modal
            open
            title={`Reset 2FA of ${admin.email}?`}
            okText="Reset 2FA"
            okButtonProps={{ danger: true }}
            onOk={() => form.submit()}
            onCancel={onClose}
            confirmLoading={reset.isPending}
        >
            <Typography.Paragraph type="secondary">
                For a lost phone. They are signed out and set up a new authenticator on their next sign-in.
            </Typography.Paragraph>
            {reset.error && <Typography.Text type="danger">{errorText(reset.error)}</Typography.Text>}
            <Form form={form} layout="vertical" onFinish={(v) => reset.mutate(v.reason, { onSuccess: () => onDone('2FA reset') })} requiredMark={false}>
                <Form.Item name="reason" label="Reason" rules={reasonRule}>
                    <Input autoFocus />
                </Form.Item>
            </Form>
        </Modal>
    );
}
