import { AppstoreOutlined, DeleteOutlined, EditOutlined, PictureOutlined, PlusOutlined, ReloadOutlined } from '@ant-design/icons';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Alert, App, Avatar, Button, Card, Flex, Form, Input, InputNumber, Modal, Select, Space, Table, Tag, Tooltip, Typography, Upload } from 'antd';
import { useState } from 'react';
import type { Game, GameInput, GameStatus } from '../api/admin';
import { useServices } from '../context';
import { lockWhile } from '../dialogs';
import { dateTime, errorText } from '../format';
import { useI18n, type MessageKey } from '../i18n';

export const gameStatuses: Record<GameStatus, { label: MessageKey; color: string; text: MessageKey }> = {
    active: { label: 'games.status.active', color: 'green', text: 'games.status.active.text' },
    maintenance: { label: 'games.status.maintenance', color: 'gold', text: 'games.status.maintenance.text' },
    hidden: { label: 'games.status.hidden', color: 'default', text: 'games.status.hidden.text' },
};

/** What platform takes for an icon (docs/10-platform.md). */
const iconTypes = 'image/png,image/jpeg,image/webp';
const maxIconBytes = 1 << 20;

type Dialog = { kind: 'edit'; game: Game | null } | { kind: 'delete'; game: Game } | null;

/** The game catalog the platform lobby lists: add, edit, icon, remove. */
export default function Games() {
    const { api } = useServices();
    const { t } = useI18n();
    const { message } = App.useApp();
    const queries = useQueryClient();
    const [dialog, setDialog] = useState<Dialog>(null);
    const games = useQuery({ queryKey: ['games'], queryFn: () => api.games() });
    const icon = useMutation({
        mutationFn: (v: { code: string; file: Blob }) => api.putGameIcon(v.code, v.file),
        onSuccess: (g) => {
            message.success(t('games.iconUpdated', { name: g.name }));
            void queries.invalidateQueries({ queryKey: ['games'] });
            void queries.invalidateQueries({ queryKey: ['audit'] });
        },
        onError: (err) => message.error(errorText(t, err)),
    });

    const columns = [
        {
            title: t('dashboard.game'),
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
        { title: t('revenue.provider'), dataIndex: 'provider', render: (p: string) => <Tag>{p}</Tag> },
        {
            title: t('common.status'),
            dataIndex: 'status',
            render: (s: GameStatus) => (
                <Tooltip title={gameStatuses[s] && t(gameStatuses[s].text)}>
                    <Tag color={gameStatuses[s]?.color}>{gameStatuses[s] ? t(gameStatuses[s].label) : s}</Tag>
                </Tooltip>
            ),
        },
        { title: t('games.sort'), dataIndex: 'sort' },
        { title: t('games.launchUrl'), dataIndex: 'launch_url', ellipsis: true },
        { title: t('games.updated'), dataIndex: 'updated_at', render: (v: string) => <span className="nowrap">{dateTime(v)}</span> },
        {
            title: t('common.actions'),
            key: 'actions',
            render: (_: unknown, g: Game) => (
                <Space size={4}>
                    <Tooltip title={t('common.edit')}>
                        <Button type="text" icon={<EditOutlined />} onClick={() => setDialog({ kind: 'edit', game: g })} aria-label={t('games.editOf', { name: g.code })} />
                    </Tooltip>
                    <Upload
                        accept={iconTypes}
                        showUploadList={false}
                        beforeUpload={(file) => {
                            if (file.size > maxIconBytes) message.error(t('games.iconTooBig'));
                            else icon.mutate({ code: g.code, file });
                            return false; // sent by the mutation, not by Upload
                        }}
                    >
                        <Tooltip title={t('games.uploadIconHint')}>
                            <Button type="text" icon={<PictureOutlined />} loading={icon.isPending && icon.variables?.code === g.code} aria-label={t('games.uploadIconOf', { code: g.code })} />
                        </Tooltip>
                    </Upload>
                    <Tooltip title={t('games.remove')}>
                        <Button type="text" danger icon={<DeleteOutlined />} onClick={() => setDialog({ kind: 'delete', game: g })} aria-label={t('games.removeOf', { name: g.code })} />
                    </Tooltip>
                </Space>
            ),
        },
    ];

    return (
        <Card
            title={t('nav.games')}
            extra={
                <Space>
                    <Button icon={<ReloadOutlined />} onClick={() => void games.refetch()} aria-label={t('common.reload')} />
                    <Button type="primary" icon={<PlusOutlined />} onClick={() => setDialog({ kind: 'edit', game: null })}>
                        {t('games.add')}
                    </Button>
                </Space>
            }
        >
            {games.error && <Typography.Text type="danger">{errorText(t, games.error)}</Typography.Text>}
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
    const { t } = useI18n();
    const refresh = useRefresh();
    const providers = useQuery({ queryKey: ['providers'], queryFn: () => api.providers() });
    const save = useMutation({
        // a new game says so: an existing code is refused, not replaced
        mutationFn: ({ code, ...g }: GameForm) => api.putGame(code, game ? g : { ...g, create: true }),
        onSuccess: (g) => {
            message.success(t(game ? 'games.saved' : 'games.added', { name: g.name }));
            refresh();
        },
    });
    const [form] = Form.useForm<GameForm>();
    return (
        <Modal open title={game ? t('games.editOf', { name: game.name }) : t('games.addTitle')} okText={game ? t('common.save') : t('games.addOk')} onOk={() => form.submit()} {...lockWhile(save.isPending, onClose)}>
            {save.error && <Alert type="error" showIcon title={errorText(t, save.error)} style={{ marginBottom: 12 }} />}
            <Form<GameForm>
                form={form}
                layout="vertical"
                requiredMark={false}
                initialValues={game ?? { status: 'hidden', sort: 0 }}
                onFinish={(v) => save.mutate({ ...v, code: game?.code ?? v.code.trim(), name: v.name.trim(), launch_url: v.launch_url?.trim() ?? '', reason: v.reason?.trim() || undefined }, { onSuccess: onClose })}
            >
                <Form.Item
                    name="code"
                    label={t('games.code')}
                    extra={game ? undefined : t('games.codeHint')}
                    rules={[
                        { required: true, message: t('games.codeRequired') },
                        { pattern: /^[a-z0-9-]{1,32}$/, message: t('games.codePattern') },
                    ]}
                >
                    <Input disabled={!!game} autoFocus={!game} />
                </Form.Item>
                <Form.Item name="provider" label={t('revenue.provider')} rules={[{ required: true, message: t('games.providerRequired') }]}>
                    <Select
                        disabled={!!game}
                        loading={providers.isLoading}
                        options={providers.data?.map((p) => ({ value: p.code, label: `${p.name} (${p.code})`, disabled: p.status !== 'active' }))}
                    />
                </Form.Item>
                <Form.Item name="name" label={t('common.name')} rules={[{ required: true, whitespace: true, message: t('games.nameRequired') }, { max: 64 }]}>
                    <Input autoFocus={!!game} />
                </Form.Item>
                <Form.Item name="status" label={t('common.status')} extra={t('games.statusHint')}>
                    <Select options={Object.entries(gameStatuses).map(([value, s]) => ({ value, label: `${t(s.label)}: ${t(s.text)}` }))} />
                </Form.Item>
                <Form.Item name="sort" label={t('games.sort')} extra={t('games.sortHint')}>
                    <InputNumber min={0} max={9999} precision={0} style={{ width: '100%' }} />
                </Form.Item>
                <Form.Item name="launch_url" label={t('games.launchUrl')} extra={t('games.launchUrlHint')} rules={[{ type: 'url', message: t('games.urlInvalid') }, { max: 255 }]}>
                    <Input placeholder="https://" />
                </Form.Item>
                <Form.Item name="reason" label={t('games.reasonOptional')}>
                    <Input maxLength={255} />
                </Form.Item>
            </Form>
        </Modal>
    );
}

function DeleteGameDialog({ game, onClose }: { game: Game; onClose: () => void }) {
    const { api } = useServices();
    const { message } = App.useApp();
    const { t } = useI18n();
    const refresh = useRefresh();
    const remove = useMutation({
        mutationFn: (reason: string) => api.deleteGame(game.code, reason || undefined),
        onSuccess: () => {
            message.success(t('games.removed', { name: game.name }));
            refresh();
        },
    });
    const [form] = Form.useForm<{ reason?: string }>();
    return (
        <Modal open title={t('games.removeOf', { name: game.name })} okText={t('games.remove')} okButtonProps={{ danger: true }} onOk={() => form.submit()} {...lockWhile(remove.isPending, onClose)}>
            <Typography.Paragraph type="secondary">{t('games.removeHint')}</Typography.Paragraph>
            {remove.error && <Alert type="error" showIcon title={errorText(t, remove.error)} style={{ marginBottom: 12 }} />}
            <Form form={form} layout="vertical" requiredMark={false} onFinish={(v) => remove.mutate(v.reason?.trim() ?? '', { onSuccess: onClose })}>
                <Form.Item name="reason" label={t('games.reasonOptional')}>
                    <Input maxLength={255} autoFocus />
                </Form.Item>
            </Form>
        </Modal>
    );
}
