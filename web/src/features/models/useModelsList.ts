import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { fetchModels, MODELS_PAGE_SIZE, type ListQuery, type ModelRow } from './api';
import { toast } from './widgets';
import { errorMessage } from '../../lib/json';

/** Loads the models list page by page and refreshes it in place. */
export function useModelsList(q: ListQuery) {
  const key = JSON.stringify(q);
  const queryRef = useRef(q);
  queryRef.current = q;
  const [models, setModels] = useState<ModelRow[]>([]);
  const [scrollId, setScrollId] = useState<string | null>(null);
  const [noMore, setNoMore] = useState(false);
  const [loading, setLoading] = useState(true);
  const [loaded, setLoaded] = useState(false);
  const seq = useRef(0);
  const modelsRef = useRef(models);
  modelsRef.current = models;
  const scrollRef = useRef(scrollId);
  scrollRef.current = scrollId;
  const allRef = useRef<ModelRow[] | null>(null);

  const reload = useCallback(async (size = MODELS_PAGE_SIZE, silent = false) => {
    const id = ++seq.current;
    if (!silent) setLoading(true);
    try {
      const res = await fetchModels(queryRef.current, null, size);
      if (id !== seq.current) return;
      allRef.current = res.all ?? null;
      setModels(res.models);
      setScrollId(res.scrollId);
      setNoMore(res.all ? res.all.length <= size : res.models.length < size);
      setLoaded(true);
    } catch (error) {
      if (id === seq.current) toast('error', `Fetch models failed: ${errorMessage(error)}`);
    } finally {
      if (id === seq.current) setLoading(false);
    }
  }, []);

  useEffect(() => { void reload(); }, [key, reload]);

  const loadMore = useCallback(async () => {
    if (allRef.current) {
      const all = allRef.current;
      const next = all.slice(0, modelsRef.current.length + MODELS_PAGE_SIZE);
      setModels(next);
      setNoMore(next.length >= all.length);
      return;
    }
    const id = ++seq.current;
    setLoading(true);
    try {
      const res = await fetchModels(queryRef.current, scrollRef.current);
      if (id !== seq.current) return;
      if (scrollRef.current && res.scrollId !== scrollRef.current) {
        toast('warn', 'Session expired');
        void reload(Math.max(modelsRef.current.length, MODELS_PAGE_SIZE));
        return;
      }
      setModels((cur) => {
        const seen = new Set(cur.map((m) => m.id));
        return [...cur, ...res.models.filter((m) => !seen.has(m.id))];
      });
      setScrollId(res.scrollId);
      setNoMore(res.models.length < MODELS_PAGE_SIZE);
    } catch (error) {
      if (id === seq.current) { setNoMore(true); toast('error', `Fetch models failed: ${errorMessage(error)}`); }
    } finally {
      if (id === seq.current) setLoading(false);
    }
  }, [reload]);

  const refresh = useCallback((silent = true) => reload(Math.max(modelsRef.current.length, MODELS_PAGE_SIZE), silent), [reload]);

  const patch = useCallback((ids: string[], changes: Partial<ModelRow>) => {
    setModels((cur) => cur.map((m) => (ids.includes(m.id) ? { ...m, ...changes } : m)));
  }, []);
  const remove = useCallback((ids: string[]) => setModels((cur) => cur.filter((m) => !ids.includes(m.id))), []);

  return useMemo(() => ({ models, noMore, loading, loaded, reload, loadMore, refresh, patch, remove }), [models, noMore, loading, loaded, reload, loadMore, refresh, patch, remove]);
}
