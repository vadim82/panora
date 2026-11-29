import { Button, Field, FormActions, Notice, Select, TextInput } from '../components/ui';
import { useLayoutEffect, useMemo, useRef, useState } from 'react';
import type { FormEvent } from 'react';
import { bridge, usePanora } from '../client';
import type { ConfiguredSearch, SearchEdit, ImageRules } from '../types';
import type { EditorCallbacks } from './editorCallbacks';
import { useSourceDraft } from './useSourceDraft';
import { useSourceEditorFocus } from './useSourceEditorFocus';
import { sourceRuleDraft, sourceRuleError, sourceRulePatch, sourceRules } from './SourceRules';
import type { SearchDraftStatus } from './WallhavenCatalog';
import { SearchThumbnail } from './SearchThumbnail';
import { useDraftCheck } from './useDraftCheck';
import { SearchFilters } from './SearchFilters';
import { ProviderField, ProviderFields } from './ProviderFields';
import { manifestDefaults } from './providerManifest';
import type { EditorField } from './providerManifest';
import { wallhavenField, wallhavenGroup, wallhavenManifest } from './wallhavenManifest';
import type { SearchFilterDraft } from './SearchFilters';

type Draft = SearchFilterDraft & {
  name: string;
  query: string;
  enabled: boolean;
  purity: string;
  sorting: string;
  order: string;
  max_pages: string;
  top_range: string;
};
const providerDefaults = manifestDefaults(wallhavenManifest);
const defaults: Draft = {
  ...sourceRuleDraft(),
  name: '',
  enabled: true,
  query: String(providerDefaults.query),
  categories: String(providerDefaults.categories),
  tags: (providerDefaults.tags as string[]).join('\n'),
  tag_match: 'any',
  colors: (providerDefaults.colors as string[]).join(','),
  purity: '111',
  sorting: String(providerDefaults.sorting),
  order: String(providerDefaults.order),
  max_pages: String(providerDefaults.max_pages),
  top_range: String(providerDefaults.top_range),
};
const values = (search: ConfiguredSearch, inherited: ImageRules): Draft => ({
  ...sourceRuleDraft(search, inherited),
  name: search.custom_name ?? search.name ?? '',
  tags: (search.tags || []).join('\n'),
  tag_match: search.tag_match ?? 'all',
  colors: (search.colors || []).map((color) => color.toLowerCase()).join(','),
  query: search.query,
  enabled: search.input_enabled,
  categories: search.categories,
  purity: /^[01]{3}$/.test(search.purity) ? search.purity : defaults.purity,
  sorting: search.sorting,
  order: search.order,
  max_pages: String(search.max_pages),
  top_range: search.top_range,
});

const searchCriteria = [
  'query',
  'categories',
  'tags',
  'tag_match',
  'colors',
  'sorting',
  'order',
  'max_pages',
  'top_range',
] as const;

type Props = EditorCallbacks & {
  search?: ConfiguredSearch;
  mutable: boolean;
  onDraftStatus(draft: SearchDraftStatus | null): void;
};

export function SearchEditor({
  search,
  mutable,
  onDirty,
  onCancel,
  onSaved,
  onDraftStatus,
}: Props) {
  const ui = usePanora();
  const config = ui.configuration!;
  const id = search?.id || undefined;
  const saved = id ? config.searches.find((input) => input.id === id) : undefined;
  const [editor, setEditor] = useSourceDraft(
    config.revision,
    id,
    () => {
      if (search) return values(search, config.rules);
      return defaults;
    },
    saved,
    config.rules,
    values,
  );
  const [notice, setNotice] = useState(''),
    [working, setWorking] = useState(false),
    [options, setOptions] = useState(false),
    [rulesOpen, setRulesOpen] = useState(false),
    [renaming, setRenaming] = useState(false),
    [validation, setValidation] = useState(0);
  const lock = useRef(false);
  const { focus, restoreAfter } = useSourceEditorFocus(ui.getState);
  const canSave = mutable && !working;
  const { draft, baseline, missing, revision } = editor;
  const existing = id && !missing;
  const pages = Number(draft.max_pages);
  const pagesError =
    !Number.isInteger(pages) || pages < 1 || pages > 100
      ? 'Use a whole number from 1 to 100 pages per refresh.'
      : undefined;
  const settings = {
    query: draft.query,
    categories: draft.categories,
    purity: draft.purity,
    tags: draft.tags ? draft.tags.split('\n') : [],
    tag_match: draft.tag_match,
    colors: draft.colors ? draft.colors.split(',') : [],
    sorting: draft.sorting,
    order: draft.order,
    max_pages: pages,
    top_range: draft.top_range,
  };
  const query = {
    revision,
    settings,
    ...(draft.rule_mode === 'custom' && { image_rules: sourceRules(draft) }),
  };
  const check = useDraftCheck(JSON.stringify(query), async () => {
    const result = await bridge('CheckWallhaven', [query]);
    if (result.error) throw new Error(result.error);
    return result.samples || [];
  });
  const changed = (Object.keys(draft) as (keyof Draft)[]).some(
    (key) => draft[key] !== baseline[key],
  );
  const dirty = changed || missing;
  useLayoutEffect(() => {
    onDirty(dirty);
  }, [dirty, onDirty]);
  function edit<K extends keyof Draft>(field: K, value: Draft[K]) {
    setEditor((current) => ({ ...current, draft: { ...current.draft, [field]: value } }));
  }
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!canSave) return;
    const origin = document.activeElement;
    setValidation((value) => value + 1);
    if (pagesError) {
      setOptions(true);
      focus.current = 'search-pages';
      setNotice('Use 1–100 pages per refresh. Your draft is kept.');
      return;
    }
    const ruleError = sourceRuleError(draft, config.rules);
    if (ruleError) {
      setRulesOpen(true);
      setNotice(ruleError.message + ' Your draft is kept.');
      focus.current = 'search-filter-rule-mode';
      return;
    }
    const edit: SearchEdit = { revision, ...(existing ? { id } : {}) };
    if (!existing || draft.name !== baseline.name) edit.name = draft.name;
    if (!existing || draft.enabled !== baseline.enabled) edit.enabled = draft.enabled;
    for (const field of searchCriteria) {
      if (!existing || draft[field] !== baseline[field])
        Object.assign(edit, { [field]: settings[field] });
    }
    if (draft.purity !== (existing ? baseline.purity : defaults.purity)) edit.purity = draft.purity;
    Object.assign(edit, sourceRulePatch(draft, baseline, Boolean(existing)));
    if (lock.current) return;
    lock.current = true;
    setWorking(true);
    const result = existing
      ? await ui.request('UpdateSearch', [edit], { mutation: true })
      : await ui.request('AddSearch', [edit], { mutation: true });
    if (!result.configuration) {
      setNotice((result.error || 'The search could not be saved.') + ' Your draft is kept.');
      restoreAfter('search-save', origin);
    } else {
      const saved = result.configuration.searches.find((entry) =>
        existing ? entry.id === id : !config.searches.some((previous) => previous.id === entry.id),
      );
      await ui.refresh();
      onSaved(
        saved?.id,
        saved?.input_enabled === false
          ? 'Search saved and turned off. Originals and history are kept.'
          : saved && !saved.enabled
            ? 'Search saved. The Wallhaven provider is disabled; this search will not rotate.'
            : 'Search saved.',
        origin,
      );
    }
    lock.current = false;
    setWorking(false);
  }
  const firstSearch = config.searches.length === 0 && !id;
  const patchRules = (patch: Partial<SearchFilterDraft>) =>
    setEditor((current) => ({ ...current, draft: { ...current.draft, ...patch } }));
  const draftStatus = useMemo((): SearchDraftStatus | null => {
    const source = { id, revision };
    if (!existing || !saved) return { ...source, reason: 'unenrolled' };
    if (!saved.enabled || !draft.enabled) return { ...source, reason: 'disabled' };
    if (
      draft.purity !== baseline.purity ||
      searchCriteria.some((key) => draft[key] !== baseline[key])
    )
      return { ...source, reason: 'criteria_changed' };
    const rules = sourceRulePatch(draft, baseline, true);
    if (!rules.image_rules && !rules.inherit_rules) return null;
    if (sourceRuleError(draft, config.rules)) return { ...source, reason: 'invalid_rules' };
    return {
      id,
      revision,
      rules: { ...(rules.image_rules ?? config.rules), max_depth: config.rules.max_depth },
    };
  }, [baseline, config.rules, draft, existing, id, revision, saved]);
  useLayoutEffect(() => onDraftStatus(draftStatus), [draftStatus, onDraftStatus]);
  useLayoutEffect(() => () => onDraftStatus(null), [onDraftStatus]);
  return (
    <div className="settings-panel source-editor search-editor">
      <form id="search-form" aria-labelledby="search-editor-title" onSubmit={submit} noValidate>
        <header className="search-editor-head">
          <h3 id="search-editor-title" tabIndex={-1}>
            {existing
              ? 'Search settings'
              : missing
                ? 'Save removed search as new'
                : 'Add Wallhaven search'}
          </h3>
          <Button
            className="search-rename"
            aria-expanded={renaming}
            aria-controls="search-name-field"
            onClick={(event) => {
              setRenaming(!renaming);
              if (!renaming) focus.current = 'search-name';
              else event.currentTarget.focus();
            }}
          >
            Rename
          </Button>
        </header>
        <fieldset id="search-fields" disabled={ui.busy || working}>
          <div id="search-name-field" hidden={!renaming}>
            <Field htmlFor="search-name">
              Name <span className="subtext">(optional)</span>
              <TextInput
                id="search-name"
                maxLength={256}
                autoComplete="off"
                placeholder="Use search terms or Wallhaven"
                value={draft.name}
                onChange={(event) => edit('name', event.target.value)}
              />
            </Field>
          </div>
          {firstSearch && (
            <p className="subtext">Including this search enables network requests to Wallhaven.</p>
          )}
          <ProviderField
            id="search-query"
            field={wallhavenField('query')}
            value={draft.query}
            optionalLabel
            onChange={(value) => edit('query', String(value))}
          />
          <Field htmlFor="search-content-rating">
            Content rating
            <Select
              id="search-content-rating"
              value={draft.purity}
              onChange={(event) => edit('purity', event.target.value)}
            >
              <option value="111">Any rating</option>
              <option value="100">General only</option>
              <option value="110">General and suggestive</option>
              <option value="101">General and explicit</option>
              <option value="010">Suggestive only</option>
              <option value="011">Suggestive and explicit</option>
              <option value="001">Explicit only</option>
            </Select>
          </Field>
          <SearchFilters
            draft={draft}
            inherited={config.rules}
            savedRuleResolution={search?.rule_resolution}
            savedRatio={(search?.effective_rules ?? search?.image_rules ?? config.rules).ratio}
            onChange={patchRules}
            rulesOpen={rulesOpen}
            onRulesOpen={setRulesOpen}
          />
          <div className="search-check-results">
            <p className="subtext">
              Check results sends this draft to Wallhaven and shows a sample of the results.
            </p>
            <Button
              variant="secondary"
              aria-busy={check.pending}
              aria-disabled={check.pending}
              disabled={!canSave || Boolean(pagesError || sourceRuleError(draft, config.rules))}
              onClick={() => {
                if (!check.pending) void check.inspect();
              }}
            >
              Check results
            </Button>
            {check.error && <Notice tone="error">{check.error}</Notice>}
            {check.changed && <p className="subtext">Search changed. Check results again.</p>}
            {check.result && (
              <>
                <p role="status">
                  {check.result.length
                    ? 'Sample from the first page · Wallhaven-reported dimensions'
                    : 'No matching wallpapers on the first page.'}
                </p>
                <div className="search-sample-list">
                  {check.result.map((sample) => (
                    <div key={sample.title}>
                      <SearchThumbnail url={sample.thumbnail} alt={sample.title} />
                      <p className="subtext">
                        {sample.width} × {sample.height}
                      </p>
                    </div>
                  ))}
                </div>
              </>
            )}
          </div>
          {!existing && (
            <label className="search-check">
              <input
                id="search-enabled"
                type="checkbox"
                checked={draft.enabled}
                onChange={(event) => edit('enabled', event.target.checked)}
              />
              Include in rotation
            </label>
          )}
        </fieldset>
        {missing && (
          <p className="subtext">
            This search was removed elsewhere. Your draft is kept; save it as a new search or
            cancel.
          </p>
        )}
        <Notice id="search-notice" hidden={!notice}>
          {notice}
        </Notice>
        <footer className="search-editor-footer">
          <div className="search-sort">
            <fieldset disabled={ui.busy || working} className="search-sort-field">
              <ProviderField
                id="search-sorting"
                field={wallhavenField('sorting')}
                value={draft.sorting}
                onChange={(value) => edit('sorting', String(value))}
              />
            </fieldset>
            <Button
              className="search-advanced-trigger"
              disabled={ui.busy || working}
              aria-expanded={options}
              aria-controls="search-advanced"
              onClick={() => setOptions(!options)}
            >
              More settings
            </Button>
          </div>
          <FormActions className="source-editor-actions search-editor-actions">
            <Button
              id="search-cancel"
              type="button"
              disabled={ui.busy || working}
              onClick={onCancel}
            >
              Cancel
            </Button>
            <Button
              id="search-save"
              pending={working}
              className="primary"
              type="submit"
              disabled={!canSave || Boolean(existing && !changed)}
            >
              {firstSearch
                ? draft.enabled
                  ? 'Add search to rotation'
                  : 'Add disabled source'
                : missing
                  ? 'Save as new search'
                  : id
                    ? 'Save'
                    : draft.enabled
                      ? 'Add search to rotation'
                      : 'Add disabled source'}
            </Button>
          </FormActions>
        </footer>
        <fieldset
          id="search-advanced"
          className="search-advanced rules-grid"
          disabled={ui.busy || working}
          hidden={!options}
        >
          <ProviderFields
            group={wallhavenGroup('advanced')}
            values={{ ...draft }}
            render={(field: EditorField) => {
              const key = field.key as 'order' | 'top_range' | 'max_pages';
              const ids = {
                order: 'search-order',
                top_range: 'search-toprange',
                max_pages: 'search-pages',
              };
              return (
                <ProviderField
                  key={key}
                  id={ids[key]}
                  field={field}
                  value={draft[key]}
                  error={validation && key === 'max_pages' ? pagesError : undefined}
                  onChange={(value) => edit(key, String(value))}
                />
              );
            }}
          />
        </fieldset>
      </form>
    </div>
  );
}
