// What the finance pages share: the period picker, CSV export, figure
// tiles and the "still changing" mark of a period not closed yet.
import { DownloadOutlined } from '@ant-design/icons';
import { useMutation } from '@tanstack/react-query';
import { App, Button, Card, DatePicker, Flex, Segmented, Statistic, Tag, Tooltip } from 'antd';
import dayjs, { type Dayjs } from 'dayjs';
import type { DayRange, ReportGroup } from '../api/admin';
import type { Download, Query } from '../api/http';
import { useServices } from '../context';
import { errorText } from '../format';
import { locale, useI18n, type MessageKey } from '../i18n';

export const DAY = 'YYYY-MM-DD';

/** The range a report opens with: the last 30 days, 12 months or 5 years. */
export function defaultRange(group: ReportGroup): [Dayjs, Dayjs] {
    const today = dayjs();
    if (group === 'month') return [today.subtract(11, 'month'), today];
    if (group === 'year') return [today.subtract(4, 'year'), today];
    return [today.subtract(29, 'day'), today];
}

/** The days a picked range covers: whole months or years when grouped so. */
export function dayRange(group: ReportGroup, [a, b]: [Dayjs, Dayjs]): DayRange {
    const unit = group === 'day' ? 'day' : group;
    return { from: a.startOf(unit).format(DAY), to: b.endOf(unit).format(DAY) };
}

export interface Period {
    group: ReportGroup;
    range: [Dayjs, Dayjs];
}

export const groupOptions: { value: ReportGroup; label: MessageKey }[] = [
    { value: 'day', label: 'reports.day' },
    { value: 'month', label: 'reports.month' },
    { value: 'year', label: 'reports.year' },
];

/** The most periods a report covers, as the services allow. */
const maxSpan: Record<ReportGroup, [number, 'day' | 'month' | 'year']> = { day: [400, 'day'], month: [36, 'month'], year: [10, 'year'] };

/** Picks the grouping and the range; a new grouping starts from its default range. */
export function PeriodPicker({ value, onChange, groups = true }: { value: Period; onChange: (p: Period) => void; groups?: boolean }) {
    const { t } = useI18n();
    const [n, unit] = maxSpan[value.group];
    return (
        <Flex gap={12} wrap align="center">
            {groups && (
                <Segmented
                    options={groupOptions.map((g) => ({ value: g.value, label: t(g.label) }))}
                    value={value.group}
                    onChange={(g) => onChange({ group: g as ReportGroup, range: defaultRange(g as ReportGroup) })}
                    data-testid="group"
                />
            )}
            <DatePicker.RangePicker
                picker={value.group === 'day' ? 'date' : value.group}
                value={value.range}
                allowClear={false}
                disabledDate={(d, info) => {
                    const from = info.from;
                    return !!from && Math.abs(d.diff(from, unit)) >= n;
                }}
                onChange={(r) => r?.[0] && r[1] && onChange({ group: value.group, range: [r[0], r[1]] })}
                data-testid="range"
            />
        </Flex>
    );
}

/** Saves a downloaded file under its name. */
export function saveFile(d: Download) {
    const url = URL.createObjectURL(d.blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = d.filename;
    document.body.appendChild(a);
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
}

/** Downloads a report as CSV; the server writes the export to the audit log. */
export function ExportButton({ report, query, disabled }: { report: 'revenue' | 'games' | 'players' | 'payments'; query: Query; disabled?: boolean }) {
    const { api } = useServices();
    const { t } = useI18n();
    const { message } = App.useApp();
    const exp = useMutation({
        mutationFn: () => api.reportCsv(report, query),
        onSuccess: saveFile,
        onError: (err) => message.error(errorText(t, err)),
    });
    return (
        <Tooltip title={t('reports.exportHint')}>
            <Button icon={<DownloadOutlined />} loading={exp.isPending} disabled={disabled} onClick={() => exp.mutate()} data-testid={`export-${report}`}>
                CSV
            </Button>
        </Tooltip>
    );
}

export interface Tile {
    title: string;
    value: string | number;
    hint?: string;
    tone?: 'up' | 'down';
}

/** A row of figures, wrapping on a narrow screen. */
export function Tiles({ tiles, loading }: { tiles: Tile[]; loading?: boolean }) {
    return (
        <Flex gap={16} wrap>
            {tiles.map((t) => (
                <Card key={t.title} size="small" loading={loading} style={{ flex: '1 1 160px' }}>
                    <Statistic
                        title={t.hint ? <Tooltip title={t.hint}>{t.title}</Tooltip> : t.title}
                        value={t.value}
                        styles={t.tone ? { content: { color: t.tone === 'up' ? '#389e0d' : '#cf1322' } } : undefined}
                        data-testid={`tile-${t.title}`}
                    />
                </Card>
            ))}
        </Flex>
    );
}

/** A period whose days are not all closed: its figures may still change. */
export function PeriodCell({ period, closed }: { period: string; closed: boolean }) {
    const { t } = useI18n();
    return (
        <Flex gap={6} align="center" className="nowrap">
            {period}
            {!closed && (
                <Tooltip title={t('reports.openHint')}>
                    <Tag color="processing">{t('reports.open')}</Tag>
                </Tooltip>
            )}
        </Flex>
    );
}

export const percent = (v: number) => `${(v * 100).toFixed(2)}%`;

/** A whole number with separators. */
export const count = (v: number) => v.toLocaleString(locale());
