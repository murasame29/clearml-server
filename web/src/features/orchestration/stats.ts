// Port of webapp-common/shared/utils/statistics.ts (addStats and range markers).
import { displayValue } from '../../lib/format';
export type DataPoint = { date: string; value: number | null; originalDate?: number };
export type Topic = { topicID: string; topicName: string; topic: number; dates: DataPoint[] };

export type StatSeries = { aggregation?: string; values: number[]; dates?: number[]; name?: string; resource_series?: StatSeries[]; isSingleResource?: boolean };
export type MetricEntry = { metric: string; dates: number[]; stats: StatSeries[] };
export type StatsEntity = Record<string, unknown> & { metrics: MetricEntry[] };
export type ParamInfo = Record<string, { title: string; multiply: number; suffix?: string }>;

const MiB = 1024 * 1024;
export const WORKER_STATS_PARAM_INFO: ParamInfo = {
  cpu_usage: { title: 'CPU', multiply: 1, suffix: 'Usage' },
  gpu_usage: { title: 'GPU', multiply: 1, suffix: 'Usage' },
  memory_used: { title: 'Memory Used', multiply: MiB },
  gpu_memory_used: { title: 'GPU', multiply: MiB, suffix: 'Memory' },
  network_rx: { title: 'Network Receive', multiply: MiB },
  network_tx: { title: 'Network Transmit', multiply: MiB },
};

/** Merges newly fetched statistics into the chart topics, keeping at most `maxPoints` per topic. */
export function addStats(
  current: Topic[] | null,
  data: StatsEntity[],
  maxPoints: number,
  requestedKeys: { key: string }[],
  entityParamName: string,
  paramInfo: ParamInfo,
): Topic[] {
  const topicIds: Record<string, number> = {};
  const topicIdFor = (id: string) => {
    if (!(id in topicIds)) topicIds[id] = Math.max(0, ...Object.values(topicIds)) + 1;
    return topicIds[id];
  };
  (current ?? []).forEach((topic) => { topicIds[topic.topicID] = topic.topic; });
  const shouldAddEntity = data.length > 1;
  return data.reduce<Topic[]>((byTopic, entityData) => {
    const entity = displayValue(entityData[entityParamName]);
    const withStats = requestedKeys.reduce<Topic[]>((topics, reqKey) => {
      const paramData = entityData.metrics.find((metric) => metric.metric === reqKey.key);
      if (!paramData) return topics;
      const param = paramData.metric;
      const stats: StatSeries[] = paramData.stats.flatMap((obj) => [
        { ...obj },
        ...(Array.isArray(obj.resource_series) ? obj.resource_series.map((item) => ({ ...item, aggregation: item.name, isSingleResource: true, dates: obj.dates })) : []),
      ]);
      return stats.reduce<Topic[]>((acc, aggData, statIndex) => {
        // A series without its own dates reuses the last dates seen, like the official addStats.
        const dates = stats.slice(0, statIndex + 1).reduce((last, item) => item.dates ?? last, paramData.dates);
        const aggregation = aggData.aggregation ? ` (${aggData.aggregation})` : '';
        const topicID = `${entity} ${param}${aggregation}`;
        const info = paramInfo[param];
        const topicName = aggData.isSingleResource
          ? `${info.title}${aggregation} ${info.suffix}`
          : `${info.title} ${info.suffix ?? ''}${aggregation}${shouldAddEntity && entity ? ` for ${entity}` : ''}`;
        const existing = acc.find((t) => t.topicID === topicID);
        const target = existing ?? { topicName, topicID, topic: topicIdFor(topicID), dates: [] };
        const known = new Set(target.dates.map((d) => d.date));
        const fresh = dates
          .filter((date) => target.dates.length === 0 || !known.has(new Date(date).toISOString()))
          .map((date) => {
            const idx = dates.indexOf(date);
            return { date: new Date(date).toISOString(), originalDate: date, value: idx > -1 ? aggData.values[idx] * info.multiply : null };
          });
        const merged = [...target.dates, ...fresh];
        const updated = { ...target, dates: merged.slice(Math.max(merged.length - maxPoints, 0)) };
        return existing ? acc.map((t) => (t === existing ? updated : t)) : [...acc, updated];
      }, topics);
    }, byTopic);
    return requestedKeys.reduce<Topic[]>((topics, reqParam) => {
      if (topics.some((topic) => topic.topicID.includes(reqParam.key))) return topics;
      const topicID = `${entity} ${reqParam.key} avg`;
      const info = paramInfo[reqParam.key];
      const topicName = `${info.title} ${info.suffix ?? ''} (avg) ${shouldAddEntity && entity ? `for ${entity}` : ''}`;
      return [...topics, { topicName, topicID, topic: topicIdFor(topicID), dates: [] }];
    }, withStats);
  }, current ?? []);
}

/** Latest timestamp, in seconds, of any topic. */
export function getLastTimestamp(data: Topic[]): number {
  return Math.max(0, ...data.map((topic) => {
    const date = topic.dates.at(-1)?.date;
    return date ? Math.floor(new Date(date).getTime() / 1000) : 0;
  }));
}

/** Drops the null points that addFullRangeMarkers put at both ends of the first topic. */
export function removeFullRangeMarkers(topics: Topic[]): Topic[] {
  const [first, ...rest] = topics;
  const trimmedEnd = first.dates.length && first.dates.at(-1)?.value === null ? first.dates.slice(0, -1) : first.dates;
  const trimmed = trimmedEnd.length && trimmedEnd[0].value === null ? trimmedEnd.slice(1) : trimmedEnd;
  return [{ ...first, dates: trimmed }, ...rest];
}

/** Adds null points at the range ends to the first topic so the chart spans the whole time frame. */
export function addFullRangeMarkers(topics: Topic[], fromDate: number, toDate: number): Topic[] {
  const [first, ...rest] = topics;
  const dates = [{ date: new Date(fromDate * 1000).toISOString(), value: null }, ...first.dates, { date: new Date(toDate * 1000).toISOString(), value: null }];
  return [{ ...first, dates }, ...rest];
}
