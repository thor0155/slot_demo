import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { Flex, Select, Table, Tag, Typography } from 'antd';
import { useState } from 'react';
import { ledgerTypes, type LedgerEntry, type LedgerType } from '../../api/platform';
import { Notice } from '../../components';
import { useApp } from '../../context';
import { credits, dateTime, signedCredits } from '../../format';
import { errorText, useI18n } from '../../i18n';

const size = 10;

const typeColor: Record<LedgerType, string> = {
    signup_bonus: 'purple',
    bet: 'default',
    payout: 'green',
    bet_rollback: 'orange',
    deposit: 'blue',
    bonus: 'cyan',
    admin_adjust: 'magenta',
};

export default function WalletHistory() {
    const { t, lang } = useI18n();
    const { api } = useApp();
    const [page, setPage] = useState(1);
    const [type, setType] = useState<LedgerType | ''>('');
    const list = useQuery({
        queryKey: ['ledger', page, type],
        queryFn: () => api.platform.ledger({ page, size, type: type || undefined }),
        placeholderData: keepPreviousData,
    });

    const columns = [
        { title: t('table.time'), dataIndex: 'created_at', render: (v: string) => <span className="nowrap">{dateTime(v, lang)}</span> },
        { title: t('table.type'), dataIndex: 'type', render: (v: LedgerType) => <Tag color={typeColor[v]}>{t(`ledger.type.${v}`)}</Tag> },
        {
            title: t('table.amount'),
            dataIndex: 'amount',
            align: 'right' as const,
            render: (v: number) => <span className={`num ${v < 0 ? 'neg' : 'pos'}`}>{signedCredits(v)}</span>,
        },
        { title: t('table.balance'), dataIndex: 'balance_after', align: 'right' as const, render: (v: number) => <span className="num">{credits(v)}</span> },
    ];

    return (
        <Flex vertical gap={16}>
            <Flex align="center" gap={8}>
                <Typography.Text type="secondary">{t('table.type')}</Typography.Text>
                <Select<LedgerType | ''>
                    value={type}
                    style={{ width: 200 }}
                    onChange={(v) => (setType(v), setPage(1))}
                    options={[{ value: '', label: t('table.allTypes') }, ...ledgerTypes.map((x) => ({ value: x, label: t(`ledger.type.${x}`) }))]}
                    aria-label={t('table.type')}
                />
            </Flex>
            {list.isError && <Notice kind="error">{errorText(t, list.error)}</Notice>}
            <Table<LedgerEntry>
                rowKey="id"
                columns={columns}
                dataSource={list.data?.items}
                loading={list.isLoading}
                locale={{ emptyText: t('table.empty') }}
                scroll={{ x: 560 }}
                pagination={{ current: page, pageSize: size, total: list.data?.page.total, onChange: setPage, showSizeChanger: false, hideOnSinglePage: true }}
            />
        </Flex>
    );
}
