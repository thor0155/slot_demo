// A report's trend by period: bars and lines over the same periods, as in
// TrendChart, from ECharts' core with only the parts drawn here.
import { BarChart, LineChart } from 'echarts/charts';
import { GridComponent, LegendComponent, TooltipComponent } from 'echarts/components';
import * as echarts from 'echarts/core';
import { CanvasRenderer } from 'echarts/renderers';
import ReactEChartsCore from 'echarts-for-react/lib/core';

echarts.use([BarChart, LineChart, GridComponent, LegendComponent, TooltipComponent, CanvasRenderer]);

export interface Series {
    name: string;
    type: 'bar' | 'line';
    data: number[];
}

export default function ReportChart({ periods, series, unit }: { periods: string[]; series: Series[]; unit: string }) {
    const option = {
        animation: false,
        tooltip: { trigger: 'axis' },
        legend: { data: series.map((s) => s.name), top: 0 },
        grid: { left: 64, right: 24, top: 48, bottom: 28 },
        xAxis: { type: 'category', data: periods },
        yAxis: { type: 'value', name: unit },
        series: series.map((s) => ({ ...s, showSymbol: false, barMaxWidth: 24 })),
    };
    return <ReactEChartsCore echarts={echarts} option={option} notMerge style={{ height: 300 }} />;
}
