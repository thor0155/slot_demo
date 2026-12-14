import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { Flex, Table, Tag } from 'antd';
import { useState } from 'react';
import type { Round } from '../../api/platform';
import { Notice } from '../../components';
import { useApp } from '../../context';
import { credits, dateTime } from '../../format';
import { errorText, useI18n } from '../../i18n';

const size = 10;

/**
 * Rounds as platform records them: bet, win and time. The grid of a round
 * stays with the game (docs/11-platform-web.md).
 */
export default function Bets() {
    const { t, lang } = useI18n();
    const { api } = useApp();
    const [page, setPage] = useState(1);
    const list = useQuery({
        queryKey: ['rounds', page],
        queryFn: () => api.platform.rounds({ page, size }),
        placeholderData: keepPreviousData,
    });
    const lobby = useQuery({ queryKey: ['lobby'], queryFn: () => api.platform.lobby() });
    const name = (code: string) => lobby.data?.games.find((g) => g.code === code)?.name ?? code;

    const columns = [
        { title: t('table.time'), dataIndex: 'created_at', render: (v: string) => <span className="nowrap">{dateTime(v, lang)}</span> },
        { title: t('table.game'), dataIndex: 'game_code', render: name },
        { title: t('table.round'), dataIndex: 'round_id', render: (v: string) => <span className="mono">{v}</span> },
        { title: t('table.bet'), dataIndex: 'bet', align: 'right' as const, render: (v: number) => <span className="num">{credits(v)}</span> },
        {
            title: t('table.win'),
            dataIndex: 'win',
            align: 'right' as const,
            render: (v: number) => <span className={`num ${v > 0 ? 'pos' : ''}`}>{credits(v)}</span>,
        },
        {
            title: t('table.status'),
            dataIndex: 'status',
            render: (s: string) => <Tag color={s === 'open' ? 'processing' : 'default'}>{t(s === 'open' ? 'round.open' : 'round.closed')}</Tag>,
        },
    ];

    return (
        <Flex vertical gap={16}>
            {list.isError && <Notice kind="error">{errorText(t, list.error)}</Notice>}
            <Table<Round>
                rowKey="id"
                columns={columns}
                dataSource={list.data?.items}
                loading={list.isLoading}
                locale={{ emptyText: t('table.empty') }}
                scroll={{ x: 720 }}
                pagination={{ current: page, pageSize: size, total: list.data?.page.total, onChange: setPage, showSizeChanger: false, hideOnSinglePage: true }}
            />
        </Flex>
    );
}
