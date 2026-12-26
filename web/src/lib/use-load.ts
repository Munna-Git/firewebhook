"use client";

import { useCallback, useEffect, useRef, useState } from "react";

type State<T> = { data?: T; error?: string; loading: boolean };

/**
 * Runs `load` on mount and whenever `deps` change; `reload()` runs it again.
 * While a reload is in flight the previous data stays on screen.
 *
 * With `refreshMs`, it re-runs on that interval while `keepRefreshing(data)`
 * is true (used to watch a delivery until it finishes). A response that
 * arrives after a newer request started is ignored.
 */
export function useLoad<T>(
  load: () => Promise<{ data?: T; error?: string }>,
  deps: unknown[],
  opts: { refreshMs?: number; keepRefreshing?: (data: T) => boolean } = {},
) {
  const [state, setState] = useState<State<T>>({ loading: true });
  const seq = useRef(0);
  const loadRef = useRef(load);

  // Always call the latest `load` without making it a dependency.
  useEffect(() => {
    loadRef.current = load;
  });

  const reload = useCallback(async () => {
    const mine = ++seq.current;
    const res = await loadRef.current();
    if (mine !== seq.current) return; // a newer request has started
    setState({ data: res.data, error: res.error, loading: false });
  }, []);

  useEffect(() => {
    void reload();
    // `deps` is the caller's list of inputs to `load`.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, deps);

  const { refreshMs, keepRefreshing } = opts;
  const data = state.data;
  useEffect(() => {
    if (!refreshMs || data === undefined || (keepRefreshing && !keepRefreshing(data))) return;
    const t = setTimeout(() => void reload(), refreshMs);
    return () => clearTimeout(t);
  }, [data, refreshMs, keepRefreshing, reload]);

  return { ...state, reload };
}
