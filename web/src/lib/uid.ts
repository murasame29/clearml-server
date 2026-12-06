import { useState } from 'react';

const counter = { value: 0 };

/** Returns a process-unique id for React keys of rows that can be edited or removed. */
export function nextUid(): string {
  counter.value += 1;
  return `row-${counter.value}`;
}

/** Keeps one stable key per row of a list whose items can be removed, without storing keys in the items. */
export function useRowKeys(length: number): { keys: string[]; remove: (index: number) => void } {
  const [stored, setStored] = useState<string[]>(() => Array.from({ length }, nextUid));
  const keys = stored.length >= length ? stored.slice(0, length) : [...stored, ...Array.from({ length: length - stored.length }, nextUid)];
  return { keys, remove: (index) => setStored(keys.filter((_, i) => i !== index)) };
}
