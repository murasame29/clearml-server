// Port of webapp-common/shared/utils/statistics.ts (addStats and range markers).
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
  let dataByTopic: Topic[] = [];
  if (current) {
    current.forEach((topic) => { topicIds[topic.topicID] = topic.topic; });
    dataByTopic = current.slice();
  }
  const shouldAddEntity = data.length > 1;
  data.forEach((entityData) => {
    const entity = entityData[entityParamName] as string;
    requestedKeys.forEach((reqKey) => {
      const paramData = entityData.metrics.find((metric) => metric.metric === reqKey.key);
      if (!paramData) return;
      const param = paramData.metric;
      const stats: StatSeries[] = [];
      paramData.stats.forEach((obj) => {
        stats.push({ ...obj });
        if (Array.isArray(obj.resource_series)) {
          obj.resource_series.forEach((item) => stats.push({ ...item, aggregation: item.name, isSingleResource: true, dates: obj.dates }));
        }
      });
      let dates: number[] = paramData.dates;
      stats.forEach((aggData) => {
        if (aggData.dates) dates = aggData.dates;
        const aggregation = aggData.aggregation ? ` (${aggData.aggregation})` : '';
        const topicID = `${entity} ${param}${aggregation}`;
        const info = paramInfo[param];
        const topicName = aggData.isSingleResource
          ? `${info.title}${aggregation} ${info.suffix}`
          : `${info.title} ${info.suffix ?? ''}${aggregation}${shouldAddEntity && entity ? ` for ${entity}` : ''}`;
        let topic = dataByTopic.find((t) => t.topicID === topicID);
        if (!topic) {
          topic = { topicName, topicID, topic: topicIdFor(topicID), dates: [] };
          dataByTopic.push(topic);
        }
        const target = topic;
        const known = new Set(target.dates.map((d) => d.date));
        const fresh = dates
          .filter((date) => target.dates.length === 0 || !known.has(new Date(date).toISOString()))
          .map((date) => {
            const idx = dates.indexOf(date);
            return { date: new Date(date).toISOString(), originalDate: date, value: idx > -1 ? aggData.values[idx] * info.multiply : null };
          });
        target.dates = [...target.dates, ...fresh];
        target.dates = target.dates.slice(Math.max(target.dates.length - maxPoints, 0));
      });
    });
    requestedKeys.forEach((reqParam) => {
      if (!dataByTopic.find((topic) => topic.topicID.includes(reqParam.key))) {
        const topicID = `${entity} ${reqParam.key} avg`;
        const info = paramInfo[reqParam.key];
        const topicName = `${info.title} ${info.suffix ?? ''} (avg) ${shouldAddEntity && entity ? `for ${entity}` : ''}`;
        dataByTopic.push({ topicName, topicID, topic: topicIdFor(topicID), dates: [] });
      }
    });
  });
  return dataByTopic;
}

export function getLastTimestamp(data: Topic[]): number {
  let last = 0;
  data.forEach((topic) => {
    const date = topic.dates.at(-1)?.date;
    const seconds = date ? Math.floor(new Date(date).getTime() / 1000) : 0;
    last = Math.max(last, seconds);
  });
  return last;
}

export function removeFullRangeMarkers(topics: Topic[]) {
  const dates = topics[0].dates;
  if (dates.length && dates.at(-1)?.value === null) dates.splice(-1, 1);
  if (dates.length && dates[0].value === null) dates.splice(0, 1);
}

export function addFullRangeMarkers(topics: Topic[], fromDate: number, toDate: number) {
  topics[0].dates.splice(0, 0, { date: new Date(fromDate * 1000).toISOString(), value: null });
  topics[0].dates.push({ date: new Date(toDate * 1000).toISOString(), value: null });
}
