import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { searchTerms } from '@/lib/search';
import { readStored, readStringList, writeStored } from '@/lib/storage';
import { DEFAULT_SORT, type SortKey } from '@/lib/sort';
import type { Filter } from '@/lib/snapshot';
import { parseShowMode, type ShowMode } from '@/lib/show';
import { DEFAULT_SIZE, isSizeBucket, type SizeBucket } from '@/lib/size';
import { DEFAULT_PAGE_SIZE, isHideMode, isPageSize, pruneHidden, type HideMode } from '@/lib/view';

export const HIDDEN_KEY = 'prd-hidden';
export const HIDE_MODE_KEY = 'prd-hidef';
export const PAGE_SIZE_KEY = 'prd-pagesize';
export const SHOW_KEY = 'prd-show';
export const OFF_KEY = 'prd-repos-off';
export const SIZE_KEY = 'prd-size';

function storedMode(): HideMode {
  const v = readStored(HIDE_MODE_KEY);
  return isHideMode(v) ? v : 'visible';
}

function storedShow(): ShowMode {
  return parseShowMode(readStored(SHOW_KEY));
}

function storedSize(): SizeBucket {
  const v = readStored(SIZE_KEY);
  return isSizeBucket(v) ? v : DEFAULT_SIZE;
}

function storedPageSize(): number {
  const v = Number(readStored(PAGE_SIZE_KEY));
  return isPageSize(v) ? v : DEFAULT_PAGE_SIZE;
}

/**
 * How the list is viewed: filter, search, sort, show, hidden pull requests, page size and page. Everything is
 * client-side. The page goes back to the first whenever what it lists changes.
 * @param existing ids in the snapshot; hidden ids that are not among them are ignored.
 */
export function useListPrefs(existing: readonly string[]) {
  const [filter, setFilterState] = useState<Filter>('all');
  const [query, setQueryState] = useState('');
  const [sort, setSortState] = useState<SortKey>(DEFAULT_SORT);
  const [reversed, setReversed] = useState(false);
  const [mode, setModeState] = useState<HideMode>(storedMode);
  const [show, setShowState] = useState<ShowMode>(storedShow);
  const [size, setSizeState] = useState<SizeBucket>(storedSize);
  const [pageSize, setPageSizeState] = useState(storedPageSize);
  const [page, setPage] = useState(0);
  const [stored, setStored] = useState(() => new Set(readStringList(HIDDEN_KEY)));
  const [off, setOffState] = useState<ReadonlySet<string>>(() => new Set(readStringList(OFF_KEY)));

  // Pruned when read, never written back on render. An empty snapshot (still loading) prunes nothing.
  const hidden = useMemo(
    () => (existing.length === 0 ? stored : pruneHidden(stored, existing)),
    [stored, existing],
  );

  // Delayed toggles (the fade-out) must build on the latest set, not the one they were made with.
  const latest = useRef(hidden);
  useEffect(() => {
    latest.current = hidden;
  }, [hidden]);

  const toggleHidden = useCallback((id: string) => {
    const next = new Set(latest.current);
    if (!next.delete(id)) next.add(id);
    latest.current = next;
    setStored(next);
    writeStored(HIDDEN_KEY, JSON.stringify([...next]));
  }, []);

  const terms = useMemo(() => searchTerms(query), [query]);

  // The setters never change, so a component that takes only these does not render for a change in
  // the others, and `prefs` itself changes only when a value does.
  const setOff = useCallback((next: ReadonlySet<string>) => {
    setOffState(next);
    writeStored(OFF_KEY, JSON.stringify([...next]));
    setPage(0);
  }, []);
  const setFilter = useCallback((f: Filter) => {
    setFilterState(f);
    setPage(0);
  }, []);
  const setQuery = useCallback((q: string) => {
    setQueryState(q);
    setPage(0);
  }, []);
  const setSort = useCallback((s: SortKey) => {
    setSortState(s);
    setPage(0);
  }, []);
  const reverse = useCallback(() => {
    setReversed((r) => !r);
    setPage(0);
  }, []);
  const setMode = useCallback((m: HideMode) => {
    setModeState(m);
    writeStored(HIDE_MODE_KEY, m);
    setPage(0);
  }, []);
  const setShow = useCallback((m: ShowMode) => {
    setShowState(m);
    writeStored(SHOW_KEY, m);
    setPage(0);
  }, []);
  const setSize = useCallback((b: SizeBucket) => {
    setSizeState(b);
    writeStored(SIZE_KEY, b);
    setPage(0);
  }, []);
  const setPageSize = useCallback((n: number) => {
    setPageSizeState(n);
    writeStored(PAGE_SIZE_KEY, String(n));
    setPage(0);
  }, []);

  return useMemo(
    () => ({
      filter,
      query,
      terms,
      sort,
      reversed,
      mode,
      show,
      size,
      pageSize,
      page,
      hidden,
      off,
      setOff,
      toggleHidden,
      setPage,
      setFilter,
      setQuery,
      setSort,
      reverse,
      setMode,
      setShow,
      setSize,
      setPageSize,
    }),
    [
      filter,
      query,
      terms,
      sort,
      reversed,
      mode,
      show,
      size,
      pageSize,
      page,
      hidden,
      off,
      setOff,
      toggleHidden,
      setFilter,
      setQuery,
      setSort,
      reverse,
      setMode,
      setShow,
      setSize,
      setPageSize,
    ],
  );
}

export type ListPrefs = ReturnType<typeof useListPrefs>;
