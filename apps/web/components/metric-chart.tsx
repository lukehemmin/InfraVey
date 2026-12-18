'use client';

import { useId, useMemo, useState } from 'react';
import {
  buildSegments,
  computeNiceMax,
  formatDateTime,
  formatTimeTick,
  type SeriesPoint,
} from '@/lib/format';
import type { Messages } from '@/lib/i18n';
import type { Locale } from '@/lib/types';

export interface ChartSeriesInput {
  id: string;
  label: string;
  colorVar: string;
  points: SeriesPoint[];
}

interface MetricChartProps {
  title: string;
  subtitle?: string;
  series: ChartSeriesInput[];
  isPercent: boolean;
  formatValue: (value: number | null) => string;
  locale: Locale;
  messages: Messages;
  loading: boolean;
  showTexture?: boolean;
}

const VIEW_WIDTH = 640;
const VIEW_HEIGHT = 236;
const MARGIN = { top: 18, right: 20, bottom: 32, left: 76 };
const PLOT_WIDTH = VIEW_WIDTH - MARGIN.left - MARGIN.right;
const PLOT_HEIGHT = VIEW_HEIGHT - MARGIN.top - MARGIN.bottom;

export function MetricChart({
  title,
  subtitle,
  series,
  isPercent,
  formatValue,
  locale,
  messages,
  loading,
  showTexture = false,
}: MetricChartProps) {
  const [viewMode, setViewMode] = useState<'chart' | 'table'>('chart');
  const [activeIndex, setActiveIndex] = useState<number | null>(null);
  const patternId = useId();

  const timeline = useMemo(() => {
    const first = series[0];
    return first ? first.points : [];
  }, [series]);

  const computed = useMemo(() => {
    const segmented = series.map((s) => ({
      ...s,
      segments: buildSegments(s.points),
    }));

    const validValues = series.flatMap((s) =>
      s.points.map((pt) => pt.value).filter((v): v is number => v !== null && Number.isFinite(v)),
    );
    const hasAnyValue = validValues.length > 0;
    const maxVal = validValues.reduce((acc, v) => (v > acc ? v : acc), 0);
    const hasNulls = series.some((s) => s.points.some((pt) => pt.value === null || !Number.isFinite(pt.value)));
    const hasGaps = hasNulls || segmented.some((s) => s.segments.length > 1);

    const yMax = computeNiceMax(maxVal, isPercent);
    const minTs = timeline.length > 0 ? timeline[0].timestampMs : 0;
    const maxTs = timeline.length > 0 ? timeline[timeline.length - 1].timestampMs : 1;
    const spanMs = Math.max(1, maxTs - minTs);

    return { segmented, yMax, hasAnyValue, hasGaps, minTs, maxTs, spanMs };
  }, [series, isPercent, timeline]);

  const latestValues = series.map((s) => ({ ...s, value: s.points.at(-1)?.value ?? null }));

  function xForTimestamp(ts: number): number {
    if (computed.maxTs === computed.minTs) return MARGIN.left + PLOT_WIDTH / 2;
    return MARGIN.left + ((ts - computed.minTs) / computed.spanMs) * PLOT_WIDTH;
  }

  function yForValue(val: number): number {
    const clamped = Math.max(0, Math.min(computed.yMax, val));
    return MARGIN.top + PLOT_HEIGHT - (clamped / computed.yMax) * PLOT_HEIGHT;
  }

  function handlePointerMove(event: React.PointerEvent<SVGSVGElement>) {
    if (timeline.length === 0) return;
    const rect = event.currentTarget.getBoundingClientRect();
    const svgX = ((event.clientX - rect.left) / rect.width) * VIEW_WIDTH;
    const clampedX = Math.max(MARGIN.left, Math.min(MARGIN.left + PLOT_WIDTH, svgX));
    const targetTs = computed.minTs + ((clampedX - MARGIN.left) / PLOT_WIDTH) * computed.spanMs;
    let bestIdx = 0;
    let bestDist = Infinity;
    for (let i = 0; i < timeline.length; i += 1) {
      const dist = Math.abs(timeline[i].timestampMs - targetTs);
      if (dist < bestDist) {
        bestDist = dist;
        bestIdx = i;
      }
    }
    setActiveIndex(bestIdx);
  }

  function handleKeyDown(event: React.KeyboardEvent<SVGSVGElement>) {
    if (timeline.length === 0) return;
    if (event.key === 'ArrowRight') {
      event.preventDefault();
      setActiveIndex((prev) => (prev === null ? 0 : Math.min(timeline.length - 1, prev + 1)));
    } else if (event.key === 'ArrowLeft') {
      event.preventDefault();
      setActiveIndex((prev) => (prev === null ? timeline.length - 1 : Math.max(0, prev - 1)));
    } else if (event.key === 'Escape') {
      setActiveIndex(null);
    }
  }

  const yTicks = [0, 0.25, 0.5, 0.75, 1].map((ratio) => computed.yMax * ratio);
  const xTicks = computed.minTs === computed.maxTs
    ? [computed.minTs]
    : [computed.minTs, computed.minTs + computed.spanMs / 2, computed.maxTs];

  const activePoint = activeIndex !== null ? timeline[activeIndex] : null;
  const activeX = activePoint ? xForTimestamp(activePoint.timestampMs) : null;

  return (
    <section
      aria-label={title}
      className={`rounded-lg border border-[var(--border-hairline)] bg-[var(--surface-1)] p-4 transition-opacity ${
        loading ? 'opacity-60' : 'opacity-100'
      }`}
    >
      <div className="mb-3 flex flex-wrap items-start justify-between gap-2">
        <div>
          <h3 className="text-sm font-semibold text-[var(--text-primary)]">{title}</h3>
          {subtitle ? <p className="mt-0.5 text-xs text-[var(--text-secondary)]">{subtitle}</p> : null}
        </div>
        <div className="flex items-center gap-2">
          <div className="inline-flex rounded-md border border-[var(--border-hairline)] bg-[var(--surface-2)] p-0.5 text-xs">
            <button
              type="button"
              onClick={() => setViewMode('chart')}
              aria-pressed={viewMode === 'chart'}
              className={`rounded px-2 py-0.5 font-medium ${
                viewMode === 'chart'
                  ? 'bg-[var(--surface-1)] text-[var(--text-primary)]'
                  : 'text-[var(--text-secondary)]'
              }`}
            >
              {messages.chartView}
            </button>
            <button
              type="button"
              onClick={() => setViewMode('table')}
              aria-pressed={viewMode === 'table'}
              className={`rounded px-2 py-0.5 font-medium ${
                viewMode === 'table'
                  ? 'bg-[var(--surface-1)] text-[var(--text-primary)]'
                  : 'text-[var(--text-secondary)]'
              }`}
            >
              {messages.tableView}
            </button>
          </div>
        </div>
      </div>

      {/* Legend for multi-series charts; single-series latest summary in primary text ink */}
      <div className="mb-3 flex flex-wrap items-center justify-between gap-3 text-xs">
        <div className="flex flex-wrap items-center gap-4">
          {latestValues.map((item) => (
            <div key={item.id} className="inline-flex items-center gap-1.5 text-[var(--text-primary)]">
              {series.length > 1 ? (
                <svg aria-hidden="true" width="18" height="8">
                  <line x1="0" x2="18" y1="4" y2="4" stroke={`var(${item.colorVar})`} strokeWidth="2" strokeDasharray={item.id === 'tx' ? '5 3' : undefined} />
                </svg>
              ) : null}
              <span className="text-[var(--text-secondary)]">
                {series.length > 1 ? item.label : messages.latestSample}:
              </span>
              <span className="font-semibold text-[var(--text-primary)]">{formatValue(item.value)}</span>
            </div>
          ))}
        </div>
        {computed.hasGaps ? <span className="text-[var(--text-secondary)]">{messages.missingGapNote}</span> : null}
      </div>

      {!computed.hasAnyValue && viewMode === 'chart' ? (
        <div className="flex h-44 items-center justify-center rounded-md border border-dashed border-[var(--border-hairline)] text-xs text-[var(--text-secondary)]">
          {messages.noSeriesData}
        </div>
      ) : viewMode === 'chart' ? (
        <div className="relative">
          <svg
            viewBox={`0 0 ${VIEW_WIDTH} ${VIEW_HEIGHT}`}
            role="img"
            tabIndex={0}
            aria-label={`${title} (${messages.chartView})`}
            onPointerMove={handlePointerMove}
            onPointerLeave={() => setActiveIndex(null)}
            onFocus={() => setActiveIndex((prev) => (prev === null && timeline.length > 0 ? timeline.length - 1 : prev))}
            onBlur={() => setActiveIndex(null)}
            onKeyDown={handleKeyDown}
            className="block h-auto w-full select-none focus:outline-none focus-visible:ring-2 focus-visible:ring-[var(--series-1)]"
          >
            {showTexture ? (
              <defs>
                <pattern id={`${patternId}-0`} width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
                  <line x1="0" y1="0" x2="0" y2="6" stroke="var(--series-1)" strokeWidth="1" strokeOpacity="0.24" />
                </pattern>
                <pattern id={`${patternId}-1`} width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(135)">
                  <line x1="0" y1="0" x2="0" y2="6" stroke="var(--series-2)" strokeWidth="1" strokeOpacity="0.24" />
                </pattern>
              </defs>
            ) : null}

            {/* Solid recessive horizontal gridlines */}
            {yTicks.map((tick, idx) => {
              const y = yForValue(tick);
              return (
                <g key={idx}>
                  <line
                    x1={MARGIN.left}
                    x2={MARGIN.left + PLOT_WIDTH}
                    y1={y}
                    y2={y}
                    stroke={idx === 0 ? 'var(--axis-rule)' : 'var(--gridline)'}
                    strokeWidth="1"
                  />
                  <text
                    x={MARGIN.left - 8}
                    y={y + 4}
                    textAnchor="end"
                    fill="var(--text-secondary)"
                    fontSize="11"
                    className="tabular-nums"
                  >
                    {formatValue(tick)}
                  </text>
                </g>
              );
            })}

            {/* X-axis ticks */}
            {xTicks.map((timestamp, idx) => {
              const x = xForTimestamp(timestamp);
              const anchor = xTicks.length === 1 ? 'middle' : idx === 0 ? 'start' : idx === xTicks.length - 1 ? 'end' : 'middle';
              return (
                <text
                  key={idx}
                  x={x}
                  y={VIEW_HEIGHT - 8}
                  textAnchor={anchor}
                  fill="var(--text-secondary)"
                  fontSize="11"
                  className="tabular-nums"
                >
                  {formatTimeTick(timestamp, locale, computed.spanMs)}
                </text>
              );
            })}

            {/* Series segments (gaps are never bridged) */}
            {computed.segmented.map((s, sIdx) =>
              s.segments.map((seg, segIdx) => {
                if (seg.points.length === 1) {
                  const pt = seg.points[0];
                  return (
                    <circle
                      key={`${s.id}-${segIdx}-pt`}
                      cx={xForTimestamp(pt.timestampMs)}
                      cy={yForValue(pt.value)}
                      r="4"
                      fill={`var(${s.colorVar})`}
                      stroke="var(--surface-1)"
                      strokeWidth="2"
                    />
                  );
                }
                const pathD = seg.points
                  .map((pt, i) => `${i === 0 ? 'M' : 'L'} ${xForTimestamp(pt.timestampMs).toFixed(2)} ${yForValue(pt.value).toFixed(2)}`)
                  .join(' ');
                const areaD = `${pathD} L ${xForTimestamp(seg.points[seg.points.length - 1].timestampMs).toFixed(2)} ${(MARGIN.top + PLOT_HEIGHT).toFixed(2)} L ${xForTimestamp(seg.points[0].timestampMs).toFixed(2)} ${(MARGIN.top + PLOT_HEIGHT).toFixed(2)} Z`;
                return (
                  <g key={`${s.id}-${segIdx}`}>
                    {showTexture ? <path d={areaD} fill={`url(#${patternId}-${sIdx % 2})`} /> : null}
                    <path
                      d={pathD}
                      fill="none"
                      stroke={`var(${s.colorVar})`}
                      strokeWidth="2"
                      strokeLinecap="round"
                      strokeLinejoin="round"
                      strokeDasharray={s.id === 'tx' ? '6 4' : undefined}
                      vectorEffect="non-scaling-stroke"
                      className="series-stroke"
                    />
                  </g>
                );
              }),
            )}

            {/* Crosshair & active markers */}
            {activeX !== null && activeIndex !== null ? (
              <g pointerEvents="none">
                <line
                  x1={activeX}
                  x2={activeX}
                  y1={MARGIN.top}
                  y2={MARGIN.top + PLOT_HEIGHT}
                  stroke="var(--axis-rule)"
                  strokeWidth="1"
                />
                {series.map((s) => {
                  const pt = s.points[activeIndex];
                  if (!pt || pt.value === null) return null;
                  return (
                    <circle
                      key={`${s.id}-active`}
                      cx={activeX}
                      cy={yForValue(pt.value)}
                      r="4.5"
                      fill={`var(${s.colorVar})`}
                      stroke="var(--surface-1)"
                      strokeWidth="2"
                    />
                  );
                })}
              </g>
            ) : null}
          </svg>

          {/* Accessible crosshair tooltip: values lead, series names follow, line keys */}
          <div className="min-h-12 pt-2">
          {activePoint && activeIndex !== null ? (
            <div
              role="status"
              aria-live="polite"
              className="flex flex-wrap items-center justify-between gap-3 rounded-md border border-[var(--border-hairline)] bg-[var(--surface-2)] px-3 py-2 text-xs"
            >
              <span className="tabular-nums text-[var(--text-secondary)]">
                {formatDateTime(activePoint.recordedAt, locale)}
              </span>
              <div className="flex flex-wrap items-center gap-4">
                {series.map((s) => {
                  const pt = s.points[activeIndex];
                  return (
                    <span key={s.id} className="inline-flex items-center gap-1.5">
                      <span
                        aria-hidden="true"
                        className="inline-block h-0.5 w-3"
                        style={{ backgroundColor: `var(${s.colorVar})` }}
                      />
                      <strong className="font-semibold text-[var(--text-primary)] tabular-nums">
                        {formatValue(pt ? pt.value : null)}
                      </strong>
                      <span className="text-[var(--text-secondary)]">{s.label}</span>
                    </span>
                  );
                })}
              </div>
            </div>
          ) : null}
          </div>
        </div>
      ) : (
        <div className="max-h-56 overflow-auto rounded-md border border-[var(--border-hairline)]">
          <table className="w-full border-collapse text-left text-xs">
            <thead className="sticky top-0 bg-[var(--surface-2)] text-[var(--text-secondary)]">
              <tr>
                <th className="px-3 py-2 font-medium">{messages.recordedAtColumn}</th>
                {series.map((s) => (
                  <th key={s.id} className="px-3 py-2 text-right font-medium">
                    {s.label}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody className="divide-y divide-[var(--border-hairline)]">
              {timeline.map((row, idx) => (
                <tr key={`${row.recordedAt}-${idx}`} className="hover:bg-[var(--hover-wash)]">
                  <td className="px-3 py-1.5 tabular-nums text-[var(--text-secondary)]">
                    {formatDateTime(row.recordedAt, locale)}
                  </td>
                  {series.map((s) => (
                    <td key={s.id} className="px-3 py-1.5 text-right tabular-nums text-[var(--text-primary)]">
                      {formatValue(s.points[idx]?.value ?? null)}
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}
