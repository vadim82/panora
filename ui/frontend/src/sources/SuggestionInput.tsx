import { useEffect, useId, useState } from 'react';
import type { ReactNode } from 'react';
import { Button, TextInput } from '../components/ui';

export type DraftEntry = { value: string; change(value: string): void };
type Suggestion = { value: string; count?: number };
export type Suggestions = ((prefix: string) => Promise<Suggestion[]>) | readonly string[];

const totals = new Intl.NumberFormat();

export function SuggestionInput({
  id,
  label,
  describedBy,
  addLabel,
  leadingControl,
  placeholder,
  suggest,
  suggestOnEmpty = false,
  selected,
  onAdd,
  draftEntry,
  approvedOnly,
  suppressSuggestions,
}: {
  id?: string;
  label: string;
  describedBy?: string;
  addLabel: string;
  leadingControl?: ReactNode;
  placeholder?: string;
  suggest?: Suggestions;
  suggestOnEmpty?: boolean;
  selected: string[];
  draftEntry?: DraftEntry;
  onAdd(value: string): boolean;
  approvedOnly?: boolean;
  suppressSuggestions?: { current: boolean };
}) {
  const listID = useId();
  const [localEntry, setLocalEntry] = useState('');
  const entry = draftEntry?.value ?? localEntry;
  const setEntry = draftEntry?.change ?? setLocalEntry;
  const [suggesting, setSuggesting] = useState(false);
  const [active, setActive] = useState(-1);
  const [response, setResponse] = useState<{
    prefix: string;
    options: Suggestion[];
    failed?: boolean;
  } | null>(null);
  const prefix = entry.trim();
  const normalized = prefix.toLowerCase();
  const selectedNames = selected.map((value) => value.toLowerCase());
  let options: Suggestion[] = [];
  if (suggesting && typeof suggest === 'function' && response?.prefix === prefix) {
    options = response.options.filter(({ value }) => !selectedNames.includes(value.toLowerCase()));
  } else if (suggesting && suggest && typeof suggest !== 'function') {
    options = suggest
      .filter((value) => {
        const name = value.toLowerCase();
        return name.startsWith(normalized) && !selectedNames.includes(name);
      })
      .slice(0, 10)
      .map((value) => ({ value }));
  }
  const expanded = Boolean(options.length);

  const lookup =
    suggesting &&
    typeof suggest === 'function' &&
    (prefix === '' ? suggestOnEmpty : prefix.length >= 2) &&
    new TextEncoder().encode(prefix).length <= 128;
  const pending = lookup && response?.prefix !== prefix;

  useEffect(() => {
    if (!lookup) return;
    let cancelled = false;
    const timer = window.setTimeout(() => {
      void suggest(prefix)
        .then((results) => {
          if (!cancelled) {
            const unique = new Map<string, Suggestion>();
            for (const option of results.slice(0, 10)) {
              const { value } = option;
              if (value.trim() && new TextEncoder().encode(value).length <= 128) {
                unique.set(value.toLowerCase(), option);
              }
            }
            setResponse({ prefix, options: [...unique.values()] });
            setActive(-1);
          }
        })
        .catch(() => {
          if (!cancelled) setResponse({ prefix, options: [], failed: true });
        });
    }, 180);
    return () => {
      window.clearTimeout(timer);
      cancelled = true;
    };
  }, [lookup, prefix, suggest]);

  useEffect(() => {
    if (expanded && active >= 0) {
      document.getElementById(`${listID}-${active}`)?.scrollIntoView?.({ block: 'nearest' });
    }
  }, [active, expanded, listID]);

  function add(value: string) {
    if (value && onAdd(value)) {
      if (suggestOnEmpty) setSuggesting(false);
      setEntry('');
      setResponse(null);
      setActive(-1);
    }
  }

  return (
    <div className="search-tag-input">
      {leadingControl}
      <div className="provider-suggest-input">
        <TextInput
          id={id}
          aria-label={label}
          aria-describedby={describedBy}
          autoComplete="off"
          placeholder={placeholder}
          maxLength={128}
          value={entry}
          role={suggest ? 'combobox' : undefined}
          aria-autocomplete={suggest ? 'list' : undefined}
          aria-expanded={suggest ? expanded : undefined}
          aria-controls={suggest ? listID : undefined}
          aria-activedescendant={expanded && active >= 0 ? `${listID}-${active}` : undefined}
          onFocus={() => setSuggesting(!suppressSuggestions?.current)}
          onClick={() => {
            if (suggestOnEmpty && !prefix) setSuggesting(true);
          }}
          onBlur={() => {
            setSuggesting(false);
            setResponse(null);
            setActive(-1);
          }}
          onChange={(event) => {
            setEntry(event.currentTarget.value);
            if (event.currentTarget.value.trim() !== prefix) setResponse(null);
            setActive(-1);
            setSuggesting(event.currentTarget.matches(':focus'));
          }}
          onKeyDown={(event) => {
            if (event.nativeEvent.isComposing) return;
            if (event.key === 'Enter') {
              event.preventDefault();
              add(options[active]?.value || (approvedOnly ? options[0]?.value || '' : prefix));
            } else if (event.key === 'ArrowDown' && suggestOnEmpty && !suggesting) {
              event.preventDefault();
              setSuggesting(true);
            } else if (expanded && (event.key === 'ArrowDown' || event.key === 'ArrowUp')) {
              event.preventDefault();
              const step = event.key === 'ArrowDown' ? 1 : -1;
              setActive(
                active === -1 && step === -1
                  ? options.length - 1
                  : (active + step + options.length) % options.length,
              );
            } else if ((expanded || (suggestOnEmpty && pending)) && event.key === 'Escape') {
              event.preventDefault();
              event.stopPropagation();
              setSuggesting(false);
              setResponse(null);
              setActive(-1);
            }
          }}
        />
        {suggestOnEmpty && lookup && !expanded && (
          <span className="subtext" role="status">
            {pending
              ? 'Looking up suggestions…'
              : response?.failed
                ? 'Suggestions unavailable. You can still enter a value.'
                : 'No more suggestions.'}
          </span>
        )}
        {suggest && (
          <ul
            id={listID}
            role="listbox"
            aria-label={`${label} suggestions`}
            tabIndex={-1}
            hidden={!expanded}
          >
            {options.map(({ value, count }, index) => (
              <li
                id={`${listID}-${index}`}
                key={value}
                role="option"
                aria-selected={index === active}
                onMouseDown={(event) => event.preventDefault()}
                onClick={() => add(value)}
              >
                {count !== undefined && Number.isSafeInteger(count) && count >= 0 ? (
                  <span className="provider-tag-option">
                    <span>{value}</span>{' '}
                    <span className="subtext">{totals.format(count)} total</span>
                  </span>
                ) : (
                  value
                )}
              </li>
            ))}
          </ul>
        )}
      </div>
      {!approvedOnly && <Button onClick={() => add(prefix)}>{addLabel}</Button>}
    </div>
  );
}
