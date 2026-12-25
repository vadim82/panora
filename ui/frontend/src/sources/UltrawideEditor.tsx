import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import { bridge } from '../client';
import { Button, Field, Notice, Select, TextInput } from '../components/ui';
import type { WideEntry, WideRequest, WideResult, SourceImageRules } from '../types';
import type { ProviderValues } from './providerManifest';
import { SuggestionInput } from './SuggestionInput';

async function request(q: WideRequest) {
  const result = await bridge('Ultrawide', [q]);
  if (result.error) throw new Error(result.error);
  return result;
}
function gallery() {
  const url = 'https://markpendlebury.github.io/ultrawide-wallpapers/';
  const native = (window as Window & { runtime?: { BrowserOpenURL?(url: string): void } }).runtime;
  if (native?.BrowserOpenURL) native.BrowserOpenURL(url);
  else window.open(url, '_blank', 'noopener,noreferrer');
}
function Preview({ entry, snapshot }: { entry: WideEntry; snapshot: string }) {
  const root = useRef<HTMLDivElement>(null);
  const dialog = useRef<HTMLDialogElement>(null);
  const [attempt, retry] = useState(0);
  const [image, setImage] = useState<string>();
  useEffect(() => {
    let active = true;
    const load = () =>
      void request({ action: 'thumbnail', id: entry.id, snapshot })
        .then((r) => {
          if (active) setImage(r.thumbnail || '');
        })
        .catch(() => {
          if (active) setImage('');
        });
    if (typeof IntersectionObserver === 'undefined') load();
    else {
      const observer = new IntersectionObserver((rows) => {
        if (rows.some((row) => row.isIntersecting)) {
          observer.disconnect();
          load();
        }
      });
      observer.observe(root.current!);
      return () => {
        active = false;
        observer.disconnect();
      };
    }
    return () => {
      active = false;
    };
  }, [entry.id, snapshot, attempt]);
  const title = entry.title || 'Untitled wallpaper';
  return (
    <div ref={root}>
      {image === '' ? (
        <Button
          onClick={() => {
            setImage(undefined);
            retry(attempt + 1);
          }}
        >
          Retry preview
        </Button>
      ) : (
        <button
          type="button"
          className="wide-card"
          disabled={!image}
          aria-label={'Preview ' + title}
          onClick={() => dialog.current?.showModal()}
        >
          {image ? (
            <img src={image} alt="" onError={() => setImage('')} />
          ) : (
            <span>Loading preview…</span>
          )}
          <strong>{title}</strong>
          <small>
            {entry.resolution}
            {entry.author && ' · ' + entry.author}
          </small>
        </button>
      )}
      <dialog
        className="wide-detail"
        ref={dialog}
        aria-label={title}
        onKeyDown={(e) => {
          if (e.key === 'Escape') e.stopPropagation();
        }}
      >
        <h3>{title}</h3>
        {image && <img src={image} alt={title} />}
        <p>
          {entry.resolution} {entry.author} ·{' '}
          {entry.ai ? 'AI flagged' : entry.ai_probable ? 'Probably AI' : 'No AI flag'}
        </p>
        <p>{entry.description}</p>
        <p className="subtext">{entry.keywords?.join(' · ')}</p>
        <div className="source-card-actions">
          <Button onClick={gallery}>Open gallery ↗</Button>
          <Button onClick={() => dialog.current?.close()}>Close</Button>
        </div>
      </dialog>
    </div>
  );
}

const date = (value: number) => new Date(value * 1000).toLocaleString();
export function UltrawideEditor({
  children,
  values,
  onChange,
  revision,
  rules,
  disabled,
}: {
  children: React.ReactNode;
  values: ProviderValues;
  onChange(v: ProviderValues): void;
  revision: string;
  rules?: SourceImageRules;
  disabled: boolean;
}) {
  const [state, setState] = useState<WideResult['state']>();
  const [stale, setStale] = useState(false);
  const [results, setResults] = useState<WideResult['check']>();
  const [message, setMessage] = useState('');
  const [error, setError] = useState('');
  const [pending, setPending] = useState('');
  const [counts, setCounts] = useState<Record<string, number>>({});
  const generation = useRef(0);
  const draft = JSON.stringify({ revision, settings: values, image_rules: rules });
  const tags = Array.isArray(values.tags)
    ? values.tags.filter((v): v is string => typeof v === 'string')
    : [];
  useLayoutEffect(() => {
    setStale(generation.current > 0);
    setResults(undefined);
    setPending('');
    setError('');
    return () => {
      generation.current = generation.current + 1;
    };
  }, [draft]);
  useEffect(() => {
    const n = generation.current;
    void request({ action: 'status' })
      .then((r) => {
        if (generation.current === n) setState(r.state);
      })
      .catch(() => {
        if (n === generation.current) setError('Could not read catalog status.');
      });
  }, []);
  const suggest = useCallback(
    async (prefix: string) => {
      const r = await request({ ...JSON.parse(draft), action: 'tags', prefix });
      const suggestions = r.check?.tags || [];
      setCounts(Object.fromEntries(suggestions.map((t) => [t.name, t.count])));
      return suggestions.map((t) => t.name);
    },
    [draft],
  );
  async function run(action: 'check' | 'refresh', more = false) {
    const n = ++generation.current;
    setError('');
    setMessage('');
    setPending(action);
    try {
      const r = await request(
        action === 'refresh'
          ? { action }
          : {
              action,
              ...JSON.parse(draft),
              ...(more && { offset: results?.entries?.length, snapshot: results?.snapshot }),
            },
      );
      if (n !== generation.current) return;
      setState(r.state);
      if (action === 'refresh') {
        const changed = state?.revision !== r.state?.revision;
        if (changed) setResults(undefined);
        setMessage(
          changed ? 'Catalog updated. Check results to browse it.' : 'Catalog is up to date.',
        );
      } else if (r.check) {
        setStale(false);
        setResults({
          ...r.check,
          entries: [...(more ? results?.entries || [] : []), ...(r.check.entries || [])],
        });
      }
    } catch (e) {
      if (n !== generation.current) return;
      setError(e instanceof Error ? e.message : 'Catalog unavailable.');
      const r = await request({ action: 'status' }).catch(() => null);
      if (r && n === generation.current) setState(r.state);
    } finally {
      if (n === generation.current) setPending('');
    }
  }
  const entries = results?.entries || [];
  return (
    <div className="wide-editor">
      <p className="subtext">
        Search markpendlebury’s GitHub collection. The first check or enabled search downloads about
        5 MB of metadata. No account required.
      </p>
      <div className="source-card-actions">
        <Button
          disabled={!!pending}
          pending={pending === 'refresh'}
          onClick={() => void run('refresh')}
        >
          {state?.revision ? 'Refresh catalog' : 'Load catalog'}
        </Button>
        <Button onClick={gallery}>Open gallery ↗</Button>
      </div>
      {state?.checked ? (
        <span className="subtext">
          Last checked {date(state.checked)} · Updated {date(state.changed)}
        </span>
      ) : null}
      {state?.retry ? (
        <span className="subtext">
          {state.revision ? 'Using saved catalog. ' : ''}Retry after {date(state.retry)}
        </span>
      ) : null}
      {message && <p role="status">{message}</p>}
      <Field htmlFor="wide-search">
        Search
        <TextInput
          id="wide-search"
          placeholder="Title, author, keywords or description"
          maxLength={512}
          value={String(values.query || '')}
          onChange={(e) => onChange({ ...values, query: e.target.value })}
        />
      </Field>
      <div className="alpha-tags">
        <span>Tags</span>
        <div className="alpha-tag-list">
          {tags.map((t) => (
            <Button
              key={t}
              aria-label={'Remove ' + t}
              onClick={() => onChange({ ...values, tags: tags.filter((x) => x !== t) })}
            >
              {t} ×
            </Button>
          ))}
        </div>
        <SuggestionInput
          label="Add an Ultrawide tag"
          placeholder={state?.revision ? 'Type to find tags…' : 'Load catalog for suggestions'}
          selected={tags}
          addLabel="Add tag"
          suggest={state?.revision ? suggest : undefined}
          renderOption={(name) => (
            <span>
              {name} · {counts[name]}
            </span>
          )}
          onAdd={(name) => {
            const tag = name.trim().toLowerCase();
            if (!tag || tags.includes(tag) || tags.length >= 32) return false;
            onChange({ ...values, tags: [...tags, tag] });
            return true;
          }}
        />
      </div>
      <div className="rules-grid">
        <Field htmlFor="wide-match">
          Match tags
          <Select
            id="wide-match"
            value={String(values.match || 'any')}
            onChange={(e) => onChange({ ...values, match: e.target.value })}
          >
            <option value="any">Any</option>
            <option value="all">All</option>
          </Select>
        </Field>
        <Field htmlFor="wide-ai">
          AI images
          <Select
            id="wide-ai"
            value={String(values.ai || 'hide')}
            onChange={(e) => onChange({ ...values, ai: e.target.value })}
          >
            <option value="hide">Hide flagged</option>
            <option value="strict">Hide flagged and probable</option>
            <option value="all">Show all</option>
          </Select>
        </Field>
        <Field htmlFor="wide-sort">
          Preview order
          <Select
            id="wide-sort"
            value={String(values.sort || 'shuffle')}
            onChange={(e) => onChange({ ...values, sort: e.target.value })}
          >
            <option value="shuffle">Stable shuffle</option>
            <option value="title">Title</option>
            <option value="resolution">Highest resolution</option>
          </Select>
        </Field>
      </div>
      <span className="subtext">AI labels are estimates.</span>
      {children}
      <div className="search-check-results">
        <Button
          pending={pending === 'check'}
          disabled={disabled || !!pending}
          onClick={() => void run('check')}
        >
          Check results
        </Button>
        {stale && !pending && <span className="subtext">Check results to preview this draft.</span>}
        {error && <Notice tone="error">{error}</Notice>}
        {results && (
          <>
            <p role="status">
              {results.total
                ? 'Showing ' + entries.length + ' of ' + results.total + ' catalog matches'
                : 'No matches. Try fewer filters or adjust image rules.'}
            </p>
            {!results.total && (
              <Button onClick={() => onChange({ ai: 'all' })}>Clear search filters</Button>
            )}
            <div className="wide-grid">
              {entries.map((x) => (
                <Preview key={results.snapshot + x.id} entry={x} snapshot={results.snapshot} />
              ))}
            </div>
            {entries.length < results.total && (
              <Button disabled={!!pending || disabled} onClick={() => void run('check', true)}>
                Show more previews
              </Button>
            )}
          </>
        )}
      </div>
    </div>
  );
}
