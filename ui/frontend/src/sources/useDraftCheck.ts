import { useLayoutEffect, useRef, useState } from 'react';

type DraftKey = string | object;
type Check<T> = { key: DraftKey; pending?: boolean; result?: T; error?: string };

export function useDraftCheck<T>(
  key: DraftKey,
  load: (signal: AbortSignal, publish: (result: NoInfer<T>) => void) => Promise<T>,
) {
  const [check, setCheck] = useState<Check<T>>();
  const active = useRef<AbortController | null>(null);
  useLayoutEffect(
    () => () => {
      active.current?.abort();
    },
    [key],
  );

  async function inspect() {
    active.current?.abort();
    const request = new AbortController();
    active.current = request;
    const publish = (result: T) => {
      if (!request.signal.aborted) setCheck({ key, result });
    };
    setCheck({ key, pending: true });
    try {
      publish(await load(request.signal, publish));
    } catch (err) {
      if (!request.signal.aborted) {
        setCheck({ key, error: err instanceof Error ? err.message : 'Could not check results.' });
      }
    } finally {
      if (active.current === request) active.current = null;
    }
  }

  const current = check?.key === key ? check : undefined;
  return {
    inspect,
    pending: Boolean(current?.pending),
    result: current?.result,
    error: current?.error,
    changed: Boolean(check && !current),
  };
}
