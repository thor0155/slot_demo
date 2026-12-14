import { AppstoreOutlined, DeleteOutlined, EditOutlined, PictureOutlined, PlusOutlined, ReloadOutlined } from '@ant-design/icons';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Alert, App, Avatar, Button, Card, Flex, Form, Input, InputNumber, Modal, Select, Space, Table, Tag, Tooltip, Typography, Upload } from 'antd';
import { useState } from 'react';
import type { Game, GameInput, GameStatus } from '../api/admin';
import { useServices } from '../context';
import { lockWhile } from '../dialogs';
import { dateTime, errorText } from '../format';

export const gameStatuses: Record<GameStatus, { label: string; color: string; text: string }> = {
    active: { label: 'Active', color: 'green', text: 'Listed in the lobby and playable' },
    maintenance: { label: 'Maintenance', color: 'gold', text: 'Listed, but cannot be launched' },
    hidden: { label: 'Hidden', color: 'default', text: 'Not listed' },
};

/** What platform takes for an icon (docs/10-platform.md). */
const iconTypes = 'image/png,image/jpeg,image/webp';
const maxIconBytes = 1 << 20;

type Dialog = { kind: 'edit'; game: Game | null } | { kind: 'delete'; game: Game } | null;

/** The game catalog the platform lobby lists: add, edit, icon, remove. */
export default function Games() {
    const { api } = useServices();
    const { message } = App.useApp();
    const queries = useQueryClient();
    const [dialog, setDialog] = useState<Dialog>(null);
    const games = useQuery({ queryKey: ['games'], queryFn: () => api.games() });
    const icon = useMutation({
        mutationFn: (v: { code: string; file: Blob }) => api.putGameIcon(v.code, v.file),
        onSuccess: (g) => {
            message.success(`Icon of ${g.name} updated`);
            void queries.invalidateQueries({ queryKey: ['games'] });
            void queries.invalidateQueries({ queryKey: ['audit'] });
        },
        onError: (err) => message.error(errorText(err)),
    });

    const columns = [
        {
            title: 'Game',
            key: 'game',
            render: (_: unknown, g: Game) => (
                <Flex align="center" gap={12}>
                    <Avatar shape="square" size={48} src={g.icon_url ?? undefined} icon={<AppstoreOutlined />} alt="" />
                    <Flex vertical>
                        <Typography.Text strong>{g.name}</Typography.Text>
                        <Typography.Text type="secondary" copyable={{ text: g.code }}>
                            {g.code}
                        </Typography.Text>
                    </Flex>
                </Flex>
            ),
        },
        { title: 'Provider', dataIndex: 'provider', render: (p: string) => <Tag>{p}</Tag> },
        {
            title: 'Status',
            dataIndex: 'status',
            render: (s: GameStatus) => (
                <Tooltip title={gameStatuses[s]?.text}>
                    <Tag color={gameStatuses[s]?.color}>{gameStatuses[s]?.label ?? s}</Tag>
                </Tooltip>
            ),
        },
        { title: 'Sort', dataIndex: 'sort' },
        { title: 'Launch URL', dataIndex: 'launch_url', ellipsis: true },
        { title: 'Updated', dataIndex: 'updated_at', render: (v: string) => <span className="nowrap">{dateTime(v)}</span> },
        {
            title: 'Actions',
            key: 'actions',
            render: (_: unknown, g: Game) => (
                <Space size={4}>
                    <Tooltip title="Edit">
                        <Button type="text" icon={<EditOutlined />} onClick={() => setDialog({ kind: 'edit', game: g })} aria-label={`Edit ${g.code}`} />
                    </Tooltip>
                    <Upload
                        accept={iconTypes}
                        showUploadList={false}
                        beforeUpload={(file) => {
                            if (file.size > maxIconBytes) message.error('The icon is over 1 MiB.');
                            else icon.mutate({ code: g.code, file });
                            return false; // sent by the mutation, not by Upload
                        }}
                    >
                        <Tooltip title="Upload icon: square PNG, JPEG or WebP, 256 to 1024 px">
                            <Button type="text" icon={<PictureOutlined />} loading={icon.isPending && icon.variables?.code === g.code} aria-label={`Upload icon of ${g.code}`} />
                        </Tooltip>
                    </Upload>
                    <Tooltip title="Remove">
                        <Button type="text" danger icon={<DeleteOutlined />} onClick={() => setDialog({ kind: 'delete', game: g })} aria-label={`Remove ${g.code}`} />
                    </Tooltip>
                </Space>
            ),
        },
    ];

    return (
        <Card
            title="Games"
            extra={
                <Space>
                    <Button icon={<ReloadOutlined />} onClick={() => void games.refetch()} aria-label="Reload" />
                    <Button type="primary" icon={<PlusOutlined />} onClick={() => setDialog({ kind: 'edit', game: null })}>
                        Add game
                    </Button>
                </Space>
            }
        >
            {games.error && <Typography.Text type="danger">{errorText(games.error)}</Typography.Text>}
            <Table<Game> rowKey="code" columns={columns} dataSource={games.data} loading={games.isLoading} scroll={{ x: 1000 }} pagination={false} data-testid="games-table" />
            {dialog?.kind === 'edit' && <GameDialog game={dialog.game} onClose={() => setDialog(null)} />}
            {dialog?.kind === 'delete' && <DeleteGameDialog game={dialog.game} onClose={() => setDialog(null)} />}
        </Card>
    );
}

function useRefresh() {
    const queries = useQueryClient();
    return () => {
        void queries.invalidateQueries({ queryKey: ['games'] });
        void queries.invalidateQueries({ queryKey: ['audit'] });
    };
}

interface GameForm extends GameInput {
    code: string;
}

/** Adds a game (game null) or edits one; the code and provider never change. */
function GameDialog({ game, onClose }: { game: Game | null; onClose: () => void }) {
    const { api } = useServices();
    const { message } = App.useApp();
    const refresh = useRefresh();
    const providers = useQuery({ queryKey: ['providers'], queryFn: () => api.providers() });
    const save = useMutation({
        // a new game says so: an existing code is refused, not replaced
        mutationFn: ({ code, ...g }: GameForm) => api.putGame(code, game ? g : { ...g, create: true }),
        onSuccess: (g) => {
            message.success(game ? `${g.name} saved` : `${g.name} added`);
            refresh();
        },
    });
    const [form] = Form.useForm<GameForm>();
    return (
        <Modal open title={game ? `Edit ${game.name}` : 'Add a game'} okText={game ? 'Save' : 'Add'} onOk={() => form.submit()} {...lockWhile(save.isPending, onClose)}>
            {save.error && <Alert type="error" showIcon message={errorText(save.error)} style={{ marginBottom: 12 }} />}
            <Form<GameForm>
                form={form}
                layout="vertical"
                requiredMark={false}
                initialValues={game ?? { status: 'hidden', sort: 0 }}
                onFinish={(v) => save.mutate({ ...v, code: game?.code ?? v.code.trim(), name: v.name.trim(), launch_url: v.launch_url?.trim() ?? '', reason: v.reason?.trim() || undefined }, { onSuccess: onClose })}
            >
                <Form.Item
                    name="code"
                    label="Code"
                    extra={game ? undefined : 'Lower-case letters, digits and dashes; it cannot change later.'}
                    rules={[
                        { required: true, message: 'Enter a code' },
                        { pattern: /^[a-z0-9-]{1,32}$/, message: 'Lower-case letters, digits and dashes, up to 32' },
                    ]}
                >
                    <Input disabled={!!game} autoFocus={!game} />
                </Form.Item>
                <Form.Item name="provider" label="Provider" rules={[{ required: true, message: 'Choose a provider' }]}>
                    <Select
                        disabled={!!game}
                        loading={providers.isLoading}
                        options={providers.data?.map((p) => ({ value: p.code, label: `${p.name} (${p.code})`, disabled: p.status !== 'active' }))}
                    />
                </Form.Item>
                <Form.Item name="name" label="Name" rules={[{ required: true, whitespace: true, message: 'Enter a name' }, { max: 64 }]}>
                    <Input autoFocus={!!game} />
                </Form.Item>
                <Form.Item name="status" label="Status" extra="Maintenance keeps the game listed but stops launches.">
                    <Select options={Object.entries(gameStatuses).map(([value, s]) => ({ value, label: `${s.label}: ${s.text}` }))} />
                </Form.Item>
                <Form.Item name="sort" label="Sort" extra="Lower comes first in the lobby.">
                    <InputNumber min={0} max={9999} precision={0} style={{ width: '100%' }} />
                </Form.Item>
                <Form.Item name="launch_url" label="Launch URL" extra="Where the lobby opens the game." rules={[{ type: 'url', message: 'Enter an http(s) URL' }, { max: 255 }]}>
                    <Input placeholder="https://" />
                </Form.Item>
                <Form.Item name="reason" label="Reason (optional)">
                    <Input maxLength={255} />
                </Form.Item>
            </Form>
        </Modal>
    );
}

function DeleteGameDialog({ game, onClose }: { game: Game; onClose: () => void }) {
    const { api } = useServices();
    const { message } = App.useApp();
    const refresh = useRefresh();
    const remove = useMutation({
        mutationFn: (reason: string) => api.deleteGame(game.code, reason || undefined),
        onSuccess: () => {
            message.success(`${game.name} removed`);
            refresh();
        },
    });
    const [form] = Form.useForm<{ reason?: string }>();
    return (
        <Modal open title={`Remove ${game.name}`} okText="Remove" okButtonProps={{ danger: true }} onOk={() => form.submit()} {...lockWhile(remove.isPending, onClose)}>
            <Typography.Paragraph type="secondary">The game leaves the lobby at once. To take it down for a while, set it to Maintenance or Hidden instead.</Typography.Paragraph>
            {remove.error && <Alert type="error" showIcon message={errorText(remove.error)} style={{ marginBottom: 12 }} />}
            <Form form={form} layout="vertical" requiredMark={false} onFinish={(v) => remove.mutate(v.reason?.trim() ?? '', { onSuccess: onClose })}>
                <Form.Item name="reason" label="Reason (optional)">
                    <Input maxLength={255} autoFocus />
                </Form.Item>
            </Form>
        </Modal>
    );
}
