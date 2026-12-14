// The dashboard's per-minute trend. ECharts is loaded from its core with
// only the parts drawn here, which keeps the bundle small.
import { BarChart, LineChart } from 'echarts/charts';
import { GridComponent, LegendComponent, TooltipComponent } from 'echarts/components';
import * as echarts from 'echarts/core';
import { CanvasRenderer } from 'echarts/renderers';
import ReactEChartsCore from 'echarts-for-react/lib/core';
import type { Minute } from '../live/protocol';

echarts.use([BarChart, LineChart, GridComponent, LegendComponent, TooltipComponent, CanvasRenderer]);

const hhmm = (ms: number) => new Date(ms).toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit' });

export default function TrendChart({ minutes }: { minutes: Minute[] }) {
    const option = {
        animation: false,
        tooltip: { trigger: 'axis' },
        legend: { data: ['Bets', 'Wins', 'Rounds'], top: 0 },
        grid: { left: 56, right: 48, top: 56, bottom: 28 },
        xAxis: { type: 'category', data: minutes.map((m) => hhmm(m.at)) },
        yAxis: [
            { type: 'value', name: 'Credits' },
            { type: 'value', name: 'Rounds', splitLine: { show: false }, minInterval: 1 },
        ],
        series: [
            { name: 'Bets', type: 'line', showSymbol: false, data: minutes.map((m) => m.bet / 100) },
            { name: 'Wins', type: 'line', showSymbol: false, data: minutes.map((m) => m.win / 100) },
            { name: 'Rounds', type: 'bar', yAxisIndex: 1, barMaxWidth: 8, itemStyle: { opacity: 0.35 }, data: minutes.map((m) => m.rounds) },
        ],
    };
    return <ReactEChartsCore echarts={echarts} option={option} notMerge style={{ height: 300 }} />;
}
