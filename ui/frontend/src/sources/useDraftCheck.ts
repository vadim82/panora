import { useLayoutEffect, useRef, useState } from 'react';

type DraftKey = string | object;
type Check<T> = { key: DraftKey; pending?: boolean; result?: T; error?: string };

export function useDraftCheck<T>(key: DraftKey, load: () => Promise<T>) {
  const [check, setCheck] = useState<Check<T>>();
  const generation = useRef(0);
  useLayoutEffect(
    () => () => {
      generation.current++;
    },
    [key],
  );

  async function inspect() {
    const request = ++generation.current;
    setCheck({ key, pending: true });
    try {
      const result = await load();
      if (generation.current === request) setCheck({ key, result });
    } catch (err) {
      if (generation.current === request) {
        setCheck({ key, error: err instanceof Error ? err.message : 'Could not check results.' });
      }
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
