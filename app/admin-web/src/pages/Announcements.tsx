import { DeleteOutlined, EditOutlined, PlusOutlined, ReloadOutlined } from '@ant-design/icons';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Alert, App, Button, Card, DatePicker, Form, Input, InputNumber, Modal, Space, Table, Tag, Tooltip, Typography } from 'antd';
import dayjs, { type Dayjs } from 'dayjs';
import { useState } from 'react';
import type { Announcement } from '../api/admin';
import { useServices } from '../context';
import { lockWhile, newKey } from '../dialogs';
import { dateTime, errorText } from '../format';

type Phase = 'scheduled' | 'live' | 'ended';

const phases: Record<Phase, { label: string; color: string }> = {
    scheduled: { label: 'Scheduled', color: 'blue' },
    live: { label: 'Live', color: 'green' },
    ended: { label: 'Ended', color: 'default' },
};

/** Whether the lobby shows a now, will later, or no longer does. */
export function phaseOf(a: Pick<Announcement, 'starts_at' | 'ends_at'>, now = new Date()): Phase {
    if (a.starts_at && new Date(a.starts_at) > now) return 'scheduled';
    if (a.ends_at && new Date(a.ends_at) <= now) return 'ended';
    return 'live';
}

type Dialog = { kind: 'edit'; item: Announcement | null } | { kind: 'delete'; item: Announcement } | null;

/** The lines the platform lobby shows, each between its start and end. */
export default function Announcements() {
    const { api } = useServices();
    const [dialog, setDialog] = useState<Dialog>(null);
    const list = useQuery({ queryKey: ['announcements'], queryFn: () => api.announcements() });

    const columns = [
        { title: 'Text', dataIndex: 'text', render: (t: string) => <Typography.Paragraph style={{ margin: 0 }} ellipsis={{ rows: 2, tooltip: t }}>{t}</Typography.Paragraph> },
        {
            title: 'Shown',
            key: 'phase',
            render: (_: unknown, a: Announcement) => {
                const p = phases[phaseOf(a)];
                return <Tag color={p.color}>{p.label}</Tag>;
            },
        },
        { title: 'From', dataIndex: 'starts_at', render: (v: string | null) => <span className="nowrap">{v ? dateTime(v) : 'Now'}</span> },
        { title: 'Until', dataIndex: 'ends_at', render: (v: string | null) => <span className="nowrap">{v ? dateTime(v) : 'No end'}</span> },
        { title: 'Sort', dataIndex: 'sort' },
        { title: 'By', dataIndex: 'operator', render: (v: string) => <Typography.Text type="secondary">{v}</Typography.Text> },
        {
            title: 'Actions',
            key: 'actions',
            render: (_: unknown, a: Announcement) => (
                <Space size={4}>
                    <Tooltip title="Edit">
                        <Button type="text" icon={<EditOutlined />} onClick={() => setDialog({ kind: 'edit', item: a })} aria-label={`Edit announcement ${a.id}`} />
                    </Tooltip>
                    <Tooltip title="Delete">
                        <Button type="text" danger icon={<DeleteOutlined />} onClick={() => setDialog({ kind: 'delete', item: a })} aria-label={`Delete announcement ${a.id}`} />
                    </Tooltip>
                </Space>
            ),
        },
    ];

    return (
        <Card
            title="Announcements"
            extra={
                <Space>
                    <Button icon={<ReloadOutlined />} onClick={() => void list.refetch()} aria-label="Reload" />
                    <Button type="primary" icon={<PlusOutlined />} onClick={() => setDialog({ kind: 'edit', item: null })}>
                        New announcement
                    </Button>
                </Space>
            }
        >
            {list.error && <Typography.Text type="danger">{errorText(list.error)}</Typography.Text>}
            <Table<Announcement> rowKey="id" columns={columns} dataSource={list.data} loading={list.isLoading} scroll={{ x: 900 }} pagination={false} data-testid="announcements-table" />
            {dialog?.kind === 'edit' && <AnnouncementDialog item={dialog.item} onClose={() => setDialog(null)} />}
            {dialog?.kind === 'delete' && <DeleteDialog item={dialog.item} onClose={() => setDialog(null)} />}
        </Card>
    );
}

function useRefresh() {
    const queries = useQueryClient();
    return () => {
        void queries.invalidateQueries({ queryKey: ['announcements'] });
        void queries.invalidateQueries({ queryKey: ['audit'] });
    };
}

interface NoticeForm {
    text: string;
    sort: number;
    starts_at?: Dayjs | null;
    ends_at?: Dayjs | null;
}

function AnnouncementDialog({ item, onClose }: { item: Announcement | null; onClose: () => void }) {
    const { api } = useServices();
    const { message } = App.useApp();
    const refresh = useRefresh();
    // one key per dialog: a retry after an unknown outcome adds it once
    const [key] = useState(newKey);
    const save = useMutation({
        mutationFn: (v: NoticeForm) => {
            const a = { text: v.text.trim(), sort: v.sort ?? 0, starts_at: v.starts_at?.toISOString() ?? null, ends_at: v.ends_at?.toISOString() ?? null };
            return item ? api.updateAnnouncement(item.id, a) : api.createAnnouncement({ ...a, idempotency_key: key });
        },
        onSuccess: () => {
            message.success(item ? 'Announcement saved' : 'Announcement added');
            refresh();
        },
    });
    const [form] = Form.useForm<NoticeForm>();
    const initial: NoticeForm = item
        ? { text: item.text, sort: item.sort, starts_at: item.starts_at ? dayjs(item.starts_at) : null, ends_at: item.ends_at ? dayjs(item.ends_at) : null }
        : { text: '', sort: 0 };
    return (
        <Modal open title={item ? 'Edit announcement' : 'New announcement'} okText={item ? 'Save' : 'Add'} onOk={() => form.submit()} {...lockWhile(save.isPending, onClose)}>
            {save.error && <Alert type="error" showIcon message={errorText(save.error)} style={{ marginBottom: 12 }} />}
            <Form<NoticeForm> form={form} layout="vertical" requiredMark={false} initialValues={initial} onFinish={(v) => save.mutate(v, { onSuccess: onClose })}>
                <Form.Item name="text" label="Text" rules={[{ required: true, whitespace: true, message: 'Enter the text' }]}>
                    <Input.TextArea rows={3} maxLength={500} showCount autoFocus />
                </Form.Item>
                <Space size={12} wrap>
                    <Form.Item name="starts_at" label="From" extra="Empty: at once">
                        <DatePicker showTime={{ format: 'HH:mm' }} format="YYYY-MM-DD HH:mm" />
                    </Form.Item>
                    <Form.Item
                        name="ends_at"
                        label="Until"
                        extra="Empty: no end"
                        dependencies={['starts_at']}
                        rules={[
                            ({ getFieldValue }) => ({
                                validator: (_, v: Dayjs | null | undefined) => {
                                    const from: Dayjs | null | undefined = getFieldValue('starts_at');
                                    return v && from && !v.isAfter(from) ? Promise.reject(new Error('Must be after the start')) : Promise.resolve();
                                },
                            }),
                        ]}
                    >
                        <DatePicker showTime={{ format: 'HH:mm' }} format="YYYY-MM-DD HH:mm" />
                    </Form.Item>
                </Space>
                <Form.Item name="sort" label="Sort" extra="Lower comes first.">
                    <InputNumber min={0} max={9999} precision={0} style={{ width: 160 }} />
                </Form.Item>
            </Form>
        </Modal>
    );
}

function DeleteDialog({ item, onClose }: { item: Announcement; onClose: () => void }) {
    const { api } = useServices();
    const { message } = App.useApp();
    const refresh = useRefresh();
    const remove = useMutation({
        mutationFn: () => api.deleteAnnouncement(item.id),
        onSuccess: () => {
            message.success('Announcement deleted');
            refresh();
        },
    });
    return (
        <Modal open title="Delete this announcement?" okText="Delete" okButtonProps={{ danger: true }} onOk={() => remove.mutate(undefined, { onSuccess: onClose })} {...lockWhile(remove.isPending, onClose)}>
            {remove.error && <Alert type="error" showIcon message={errorText(remove.error)} style={{ marginBottom: 12 }} />}
            <Typography.Paragraph>{item.text}</Typography.Paragraph>
            <Typography.Text type="secondary">The lobby stops showing it at once.</Typography.Text>
        </Modal>
    );
}
