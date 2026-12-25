import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import type { FormEvent } from 'react';
import { bridge, usePanora } from '../client';
import { Button, Field, FormActions, Notice, TextInput } from '../components/ui';
import type {
  ProviderMatchResult,
  ConfiguredInput,
  ProviderEditorDescription,
  ProviderInputEdit,
} from '../types';
import { ProviderResults } from './ProviderResults';
import { useDraftCheck } from './useDraftCheck';
import type { EditorCallbacks } from './editorCallbacks';
import { AlphaCodersFields, AlphaCodersResults } from './AlphaCodersFields';
import { ProviderField, ProviderFields } from './ProviderFields';
import { fieldError, fieldVisible, manifestDefaults, manifestFields } from './providerManifest';
import type { EditorManifest, ProviderValues } from './providerManifest';
import {
  preserveSourceRuleEdits,
  SourceRules,
  sourceRuleDraft,
  sourceRuleError,
  sourceRulePatch,
  sourceRules,
} from './SourceRules';

let checkSequence = 0;

type Props = EditorCallbacks & {
  description?: ProviderEditorDescription;
  providerID: string;
  input?: ConfiguredInput;
  mutable: boolean;
};

const same = (left: unknown, right: unknown) => JSON.stringify(left) === JSON.stringify(right);
const changedValues = (draft: ProviderValues, saved: ProviderValues) =>
  Object.keys({ ...saved, ...draft }).some((key) => !same(draft[key], saved[key]));

export function ProviderEditor(props: Props) {
  const manifest = props.description?.editor;
  if (!manifest || manifest.version !== 1) {
    return (
      <div className="settings-panel source-editor">
        <h3 id="provider-editor-title" tabIndex={-1}>
          {props.input?.name || props.description?.name || 'Provider settings'}
        </h3>
        <Notice tone="error">
          {props.description?.editor_error ||
            'Install a compatible version of this provider and restart the service to open its settings.'}
        </Notice>
        <Button onClick={props.onCancel}>Close</Button>
      </div>
    );
  }
  return <ManifestEditor {...props} manifest={manifest} />;
}

function ManifestEditor({
  description,
  providerID,
  input,
  manifest,
  mutable,
  onDirty,
  onCancel,
  onSaved,
}: Props & { manifest: EditorManifest }) {
  const ui = usePanora();
  const config = ui.configuration!;
  const defaults = useMemo(() => manifestDefaults(manifest), [manifest]);
  const fields = useMemo(() => manifestFields(manifest), [manifest]);
  const [editor, setEditor] = useState(() => {
    const saved = { ...defaults, ...input?.values };
    const name = input?.name || description?.name || '';
    const rules = sourceRuleDraft(input || { effective_rules: config.rules }, config.rules);
    return {
      revision: config.revision,
      saved,
      values: saved,
      savedName: name,
      name,
      rules,
      savedRules: rules,
      missing: false,
    };
  });
  const { values, rules, name } = editor;
  const alpha = providerID === 'alpha-coders';
  const [alphaConnected, setAlphaConnected] = useState(false);
  const updateAlphaConnection = useCallback(
    (connected: boolean) => setAlphaConnected(connected),
    [],
  );
  const [enabled, setEnabled] = useState(true);
  const [showErrors, setShowErrors] = useState(false);
  const [showNameError, setShowNameError] = useState(false);
  const [notice, setNotice] = useState('');
  const [working, setWorking] = useState(false);
  const lock = useRef(false);
  const restore = useRef(false);
  const existing = input && !editor.missing;
  const [pendingFields, setPendingFields] = useState<Record<string, string>>({});
  const pendingField = fields.find(
    (field) => pendingFields[field.key]?.trim() && fieldVisible(field, values),
  );
  const dirtyValues = changedValues(values, editor.saved);
  const dirty =
    Boolean(pendingField) ||
    editor.missing ||
    dirtyValues ||
    name !== editor.savedName ||
    !same(rules, editor.savedRules) ||
    (!input && !enabled);

  useEffect(() => {
    setEditor((current) => {
      if (current.revision === config.revision) return current;
      if (!input) return { ...current, revision: config.revision };
      const saved = config.inputs?.find(
        ({ id, provider_id }) => id === input.id && provider_id === providerID,
      );
      if (!saved) return { ...current, revision: config.revision, missing: true };
      const baseline = { ...defaults, ...saved.values };
      const nextValues = { ...baseline };
      for (const key of Object.keys({ ...current.saved, ...current.values })) {
        if (!same(current.values[key], current.saved[key])) nextValues[key] = current.values[key];
      }
      const savedRules = sourceRuleDraft(saved, config.rules);
      return {
        ...current,
        saved: baseline,
        savedRules,
        savedName: saved.name,
        name: current.name === current.savedName ? saved.name : current.name,
        rules: preserveSourceRuleEdits(current.rules, current.savedRules, savedRules),
        values: nextValues,
        missing: false,
        revision: config.revision,
      };
    });
  }, [config, defaults, input, providerID]);
  useLayoutEffect(() => onDirty(dirty), [dirty, onDirty]);
  const lookup = useMemo(
    () =>
      Object.fromEntries(
        fields
          .filter((field) => field.suggest)
          .map(({ key }) => [
            key,
            async (prefix: string) => {
              const result = await bridge('SuggestProviderInput', [
                { provider_id: providerID, field: key, prefix, limit: 10 },
              ]);
              if (result.error) throw new Error(result.error);
              const values = result.values ?? [];
              const counts = result.counts?.length === values.length ? result.counts : undefined;
              return values.map((value, index) => ({ value, count: counts?.[index] }));
            },
          ]),
      ),
    [fields, providerID],
  );
  const previewSource = config.inputs?.find(
    ({ id, provider_id }) => id === input?.id && provider_id === providerID,
  );

  useLayoutEffect(() => {
    if (!working && restore.current) {
      restore.current = false;
      if (ui.getState().page === 'providers' && document.activeElement === document.body) {
        document.getElementById('provider-editor-save')?.focus();
      }
    }
  });

  function validatedSettings(saving = true) {
    const invalid = fields.find(
      (field) => fieldVisible(field, values) && fieldError(field, values[field.key]),
    );
    const ruleError = sourceRuleError(rules, config.rules);
    const missingName = saving && !name.trim();
    if (missingName || invalid || ruleError) {
      setShowErrors(true);
      setShowNameError(missingName);
      const target = missingName
        ? 'provider-input-name'
        : invalid
          ? `provider-field-${invalid.key}`
          : `provider-rule-${rules.rule_mode === 'inherit' ? 'rule-mode' : ruleError?.field}`;
      requestAnimationFrame(() => document.getElementById(target)?.focus());
      return;
    }
    const cleaned = { ...values };
    for (const field of fields) {
      if (field.control === 'integer') {
        const number = cleaned[field.key];
        if (number === '' || number === undefined) delete cleaned[field.key];
        else cleaned[field.key] = Number(number);
      }
    }
    return cleaned;
  }

  // Track draft identity so an edit followed by undo cannot revive an old request.
  const countScope = useMemo(
    () => ({
      values,
      rules,
      revision: editor.revision,
      pendingField,
      providerID,
      page: ui.page,
      connected: ui.connected,
      instance: ui.snapshot?.status?.instance_id,
    }),
    [
      values,
      rules,
      editor.revision,
      pendingField,
      providerID,
      ui.page,
      ui.connected,
      ui.snapshot?.status?.instance_id,
    ],
  );
  const count = useDraftCheck<(ProviderMatchResult & { count: number }) | undefined>(
    countScope,
    async (signal, publish) => {
      const settings = validatedSettings(false);
      if (!settings) return;
      const id = String(++checkSequence);
      signal.addEventListener(
        'abort',
        () => {
          void bridge('CancelProviderCount', [id]).catch(() => {});
        },
        { once: true },
      );
      const result = await bridge('CountProviderMatches', [
        {
          provider_id: providerID,
          revision: editor.revision,
          settings,
          ...(rules.rule_mode === 'custom' && { image_rules: sourceRules(rules) }),
        },
        id,
      ]);
      if (result.error) throw new Error(result.error);
      if (result.count === undefined) throw new Error('The provider did not return a match count.');
      const metadata = { ...result, count: result.count };
      if (!result.sample_token || signal.aborted) return metadata;
      publish(metadata);
      try {
        const { samples } = await bridge('ProviderSamples', [result.sample_token, id]);
        return { ...metadata, samples };
      } catch {
        return metadata;
      }
    },
  );

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (
      pendingField ||
      !mutable ||
      (alpha && !alphaConnected) ||
      lock.current ||
      (existing && !dirty)
    )
      return;
    const cleaned = validatedSettings();
    if (!cleaned) return;
    const origin = document.activeElement;
    const patch: ProviderInputEdit = {
      revision: editor.revision,
      provider_id: providerID,
      ...(!existing || name !== editor.savedName ? { name: name.trim() } : {}),
      ...(!existing || dirtyValues ? { values: cleaned } : {}),
      ...sourceRulePatch(rules, editor.savedRules, Boolean(existing)),
      ...(existing ? { id: input.id } : { enabled }),
    };
    lock.current = true;
    setWorking(true);
    setNotice('');
    try {
      const result = existing
        ? await ui.request('UpdateProviderInput', [patch], { mutation: true })
        : await ui.request('AddProviderInput', [patch], { mutation: true });
      if (!result.configuration) {
        setNotice(`${result.error || 'The source could not be saved.'} Your draft is kept.`);
        restore.current = [document.body, origin].includes(document.activeElement);
        return;
      }
      const saved = result.configuration.inputs?.find(
        ({ id, provider_id }) =>
          provider_id === providerID &&
          (existing
            ? id === input.id
            : !config.inputs?.some(
                (previous) => previous.provider_id === providerID && previous.id === id,
              )),
      );
      await ui.refresh();
      onSaved(
        saved?.id,
        saved?.input_enabled === false
          ? 'Source saved and out of rotation. Use the source menu to include it.'
          : saved && !saved.enabled
            ? 'Source saved. Its provider is disabled. Enable the provider in the configuration file to start rotation.'
            : saved
              ? 'Source saved and included in rotation.'
              : 'Source saved. Check its rotation status in Sources.',
        origin,
      );
    } finally {
      lock.current = false;
      setWorking(false);
    }
  }
  const activeRules = rules.rule_mode === 'custom' ? sourceRules(rules) : config.rules;
  const selectedField = fields.find((field) => {
    const value = values[field.key];
    return (
      fieldVisible(field, values) &&
      !field.required &&
      ((Array.isArray(value) && value.length > 0) ||
        (field.control === 'text' && typeof value === 'string' && value.trim()))
    );
  });
  const suggestion = selectedField
    ? `Try removing a value from ${selectedField.label}.`
    : activeRules.ratio !== 'any'
      ? 'Try choosing Any ratio.'
      : activeRules.exact_resolutions?.length
        ? 'Try removing exact size restrictions.'
        : activeRules.min_width > 1 || activeRules.min_height > 1
          ? 'Try lowering the minimum resolution.'
          : 'Try a broader search or review the provider’s options.';
  const title = existing
    ? `${description?.name || 'Provider'} settings`
    : editor.missing
      ? 'Save removed source as new'
      : `Add ${description?.name || 'source'}`;

  return (
    <div
      className={`settings-panel source-editor manifest-source-editor${alpha ? ' alpha-source-editor' : ''}`}
    >
      <form
        aria-labelledby="provider-editor-title"
        noValidate
        onSubmit={(event) => void save(event)}
      >
        <h3 id="provider-editor-title" tabIndex={-1}>
          {title}
        </h3>
        <fieldset disabled={working || ui.busy}>
          <Field
            htmlFor="provider-input-name"
            error={showNameError && !name.trim() ? 'Enter a source name.' : undefined}
          >
            Name
            <TextInput
              id="provider-input-name"
              maxLength={256}
              value={name}
              onChange={(event) =>
                setEditor((current) => ({ ...current, name: event.target.value }))
              }
            />
          </Field>
          {alpha && (
            <AlphaCodersFields
              values={values}
              onConnection={updateAlphaConnection}
              onChange={(values) => setEditor((current) => ({ ...current, values }))}
            />
          )}
          {manifest.groups.map((group) => (
            <ProviderFields
              key={group.id}
              group={group}
              values={values}
              render={(field) => (
                <ProviderField
                  key={field.key}
                  id={`provider-field-${field.key}`}
                  field={field}
                  value={values[field.key]}
                  error={showErrors ? fieldError(field, values[field.key]) : undefined}
                  draftEntry={{
                    value: pendingFields[field.key] ?? '',
                    change: (value) =>
                      setPendingFields((current) => ({ ...current, [field.key]: value })),
                  }}
                  suggest={mutable && ui.page === 'providers' ? lookup[field.key] : undefined}
                  onChange={(value) =>
                    setEditor((current) => ({
                      ...current,
                      values: {
                        ...current.values,
                        [field.key]:
                          field.control === 'integer' && value !== '' ? Number(value) : value,
                      },
                    }))
                  }
                />
              )}
            />
          ))}
          {(!alpha || alphaConnected) && (
            <SourceRules
              prefix="provider-rule"
              provider={providerID}
              inputID={input?.id || null}
              revision={editor.revision}
              downloadedOnly={!alpha}
              enrolled={Boolean(existing && previewSource?.enabled && !dirtyValues)}
              draft={rules}
              inherited={config.rules}
              disabled={!mutable || working}
              validate={showErrors}
              onChange={(patch) =>
                setEditor((current) => ({ ...current, rules: { ...current.rules, ...patch } }))
              }
            />
          )}
          {!existing && (
            <label className="search-check">
              <input
                type="checkbox"
                checked={enabled}
                onChange={(event) => setEnabled(event.target.checked)}
              />
              Include in rotation
            </label>
          )}
          {pendingField && (
            <p role="status">
              Press Enter in {pendingField.label} to add the value, or clear the field before
              checking or saving.
            </p>
          )}
          {!alpha && (
            <div className="search-check-results">
              <Button
                variant="secondary"
                aria-busy={count.pending}
                aria-disabled={count.pending || !mutable || Boolean(pendingField)}
                disabled={!mutable || Boolean(pendingField)}
                onClick={() => {
                  if (!count.pending) void count.inspect();
                }}
              >
                {count.pending ? 'Checking…' : 'Check results'}
              </Button>
              {count.error && <Notice tone="error">{count.error}</Notice>}
              {count.result && <ProviderResults {...count.result} suggestion={suggestion} />}
            </div>
          )}
          {alpha && alphaConnected && (
            <AlphaCodersResults
              disabled={!mutable || Boolean(sourceRuleError(rules, config.rules))}
              query={{
                action: 'check',
                revision: editor.revision,
                settings: values,
                ...(rules.rule_mode === 'custom' && { image_rules: sourceRules(rules) }),
              }}
            />
          )}
        </fieldset>
        {editor.missing && (
          <p className="subtext">The saved source was removed. Your draft is kept.</p>
        )}
        {notice && <Notice tone="error">{notice}</Notice>}
        <FormActions>
          <Button onClick={onCancel} disabled={working || ui.busy}>
            Cancel
          </Button>
          <Button
            id="provider-editor-save"
            type="submit"
            variant="primary"
            pending={working}
            disabled={
              !mutable ||
              Boolean(pendingField) ||
              (alpha && !alphaConnected) ||
              Boolean(existing && !dirty)
            }
          >
            {existing ? 'Save' : editor.missing ? 'Save as new source' : 'Add source'}
          </Button>
        </FormActions>
      </form>
    </div>
  );
}
