export type DataPoint = { date: string; value: number | null; originalDate?: number };
export type Topic = { topicID: string; topicName: string; topic: number; dates: DataPoint[] };
