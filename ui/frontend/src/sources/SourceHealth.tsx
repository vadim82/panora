import { Button, Notice, TextInput } from '../components/ui';
import { useRef, useState } from 'react';
import { copyText, usePanora } from '../client';
import { playbackWarnings } from '../now/playbackWarnings';
import type { ClientContext } from '../client';
import type { useOnboarding } from '../onboarding/Onboarding';
import type { Configuration, Failure, HistoryEntry, ProviderHealth, Retry } from '../types';
import {
  alphaCountKey,
  DraftSearchMatches,
  SavedSearchCount,
  useSearchCounts,
} from './WallhavenCatalog';
import type { SearchDraftStatus } from './WallhavenCatalog';

export const providerLabel = (id: string, config?: Configuration | null): string =>
  ({
    local: 'Local folders',
    wallhaven: 'Wallhaven',
    'alpha-coders': 'Alpha Coders',
    omarchy: 'Omarchy theme',
  })[id] ||
  config?.provider_editors?.find((provider) => provider.id === id)?.name ||
  'Image provider';
const stateLabels: Record<string, string> = {
  disabled: 'Disabled',
  pending: 'Waiting for a check',
  refreshing: 'Checking images…',
  ready: 'Check complete',
  empty: 'No results',
  failed: 'Needs attention',
  retrying: 'Waiting to retry',
};
export function sourceAttention(
  providers: ProviderHealth[] = [],
  config?: Configuration | null,
): string {
  return providers
    .filter((provider) => provider.enabled && provider.state !== 'disabled')
    .map((provider) => {
      const inputs = provider.inputs.filter((input) => input.state !== 'disabled');
      const retries = [
        ...(provider.retries || []),
        ...inputs.flatMap((input) => input.retries || []),
      ];
      const rateLimit = retries.find((retry) => retry.failure.code === 'rate_limited');
      const failedInput = inputs.find((input) => input.failure);
      const failure = rateLimit?.failure ?? failedInput?.failure ?? retries[0]?.failure;
      const label = providerLabel(provider.id, config);
      if (!failure) return provider.state === 'failed' ? `Panora could not check ${label}.` : '';
      const matchingRetry = retries.find((retry) => sameFailure(retry.failure, failure));
      const next = matchingRetry?.next_retry ?? failedInput?.next_refresh;
      return (
        failureText(failure, provider.id, label) +
        (next ? ` Can check again at ${clock(next)}.` : '')
      );
    })
    .filter(Boolean)
    .join(' ');
}
export function clock(value?: string): string {
  if (!value) return 'Time unavailable';
  const date = new Date(value);
  return Number.isNaN(date.getTime())
    ? 'Time unavailable'
    : date.toLocaleString([], {
        month: 'short',
        day: 'numeric',
        hour: 'numeric',
        minute: '2-digit',
      });
}
function sameFailure(first: Failure, second: Failure): boolean {
  return (
    first.code === second.code && (!first.stage || !second.stage || first.stage === second.stage)
  );
}
function sameRetry(first: Retry, second: Retry): boolean {
  return first.next_retry === second.next_retry && sameFailure(first.failure, second.failure);
}
export function failureText(failure: Failure, provider: string, label?: string): string {
  const local = provider === 'local';
  const subject = label || 'This source';
  const credentialHelp = provider === 'alpha-coders' ? ' Use Manage key in Sources.' : '';
  const messages: Record<string, string> = {
    unavailable: local
      ? 'Folder access is unavailable. Check that the folder is connected and Panora can read it.'
      : `${subject} is unavailable. Check your internet connection.`,
    rate_limited: `${subject} reached its API rate limit.`,
    auth_required: `${subject} requires credentials.${credentialHelp}`,
    auth_rejected: `${subject} rejected its credentials.${credentialHelp}`,
    invalid_config: 'The source settings need attention. Review the saved folder or search.',
    not_found: local
      ? 'The folder or an image could not be found. Check the saved location and folder access.'
      : 'The source could not find a search input or image.',
    timeout: `${subject} took too long to respond.`,
    canceled: `The last check for ${label || 'this source'} was interrupted.`,
    download_failed:
      'An original image could not be downloaded. Other eligible local or cached images can still be used when available.',
    invalid_content:
      'An image could not be used: its bytes are invalid or exceed supported image limits. Your original files are kept.',
    filter_mismatch:
      'An inspected image does not match the current image rules. Review the rules if too many images are skipped.',
    cache_failed:
      'Panora could not prepare the cached image. Check storage and available disk space.',
    resolve_failed:
      'The source could not locate an original image. Other eligible images can still be used when available.',
    unsupported: 'This source returned an unsupported operation or image format.',
    discovery_failed:
      'Panora could not finish checking this source. Review its settings and connection.',
  };
  const message = messages[failure.code] || 'Panora could not complete the source check.';
  return label && !message.includes(label) ? `${label} — ${message}` : message;
}
function Retries({
  retries,
  provider,
  label,
}: {
  retries: Retry[];
  provider: string;
  label?: string;
}) {
  return (
    <>
      {retries.map((retry, index) => (
        <div className="source-retry" key={`${retry.scope}-${retry.failure.code}-${index}`}>
          <p className="source-failure">{failureText(retry.failure, provider, label)}</p>
          <p className="source-time">Can check again at {clock(retry.next_retry)}</p>
          <details>
            <summary>Retry details</summary>
            <p>
              {retry.attempts || 0} {retry.attempts === 1 ? 'attempt' : 'attempts'} ·{' '}
              {retry.affected_images ? `${retry.affected_images} affected images · ` : ''}
              {retry.failure.stage || retry.scope || 'Source check'} · {retry.failure.code}
            </p>
          </details>
        </div>
      ))}
    </>
  );
}
export function desktopIssue(reason?: string) {
  return [
    'backend_ambiguous',
    'backend_unavailable',
    'desktop_capabilities_unavailable',
    'unsupported_presentation',
  ].includes(reason || '');
}

type RuleTarget = 'desktop' | 'shared' | 'sources' | { providerID: string; id: string };

export function imageRuleTarget(
  ui: ClientContext,
  entry?: HistoryEntry | null,
  reason = entry?.reason,
): RuleTarget {
  if (desktopIssue(reason)) return 'desktop';
  const config = ui.liveConfiguration || ui.configuration;
  if (!config) return 'sources';
  const id =
    entry?.source_id ||
    (entry && entry.id === ui.snapshot?.status?.current?.id
      ? ui.snapshot.status.current.source_id
      : undefined);
  const sources = [
    ...config.folders.map((input) => ({ providerID: 'local', input })),
    ...config.searches.map((input) => ({ providerID: 'wallhaven', input })),
    ...(config.omarchy_theme ? [{ providerID: 'omarchy', input: config.omarchy_theme }] : []),
    ...(config.inputs || []).map((input) => ({ providerID: input.provider_id, input })),
  ];
  let source = sources.find((item) => item.providerID === entry?.provider && item.input.id === id);
  if (ui.page === 'now' && !source?.input.enabled) {
    // A failed selection may precede the first acceptance or follow a source
    // being disabled. Only route to a specific override when unambiguous.
    const active = sources.filter((item) => item.input.enabled);
    if (active.length === 1) source = active[0];
    else if (!active.length || active.some((item) => item.input.image_rules)) return 'sources';
    else source = undefined;
  } else if (!source && id) return 'sources';
  const input = source?.input;
  const resolution = input && 'rule_resolution' in input ? input.rule_resolution : undefined;
  if (
    reason === 'rule_unavailable' &&
    desktopIssue(
      resolution?.reason || (!input?.image_rules ? config.rule_resolution?.reason : undefined),
    )
  )
    return 'desktop';
  return source?.input.image_rules
    ? { providerID: source.providerID, id: source.input.id }
    : 'shared';
}

export function reviewImageRules(
  ui: ClientContext,
  flow: ReturnType<typeof useOnboarding>,
  target: RuleTarget,
) {
  if (typeof target === 'object') {
    flow.openSource({ kind: 'review', ...target });
    return;
  }
  if (target === 'sources') {
    ui.navigate('providers');
    return;
  }
  const desktop = target === 'desktop';
  ui.navigate('settings');
  requestAnimationFrame(() => {
    if (ui.getState().page !== 'settings') return;
    const details = document.getElementById(desktop ? 'desktop-options' : 'image-filters');
    if (details instanceof HTMLDetailsElement && !details.hidden) {
      details.open = true;
      details.querySelector('summary')?.focus();
      details.scrollIntoView?.({ block: 'nearest' });
    } else document.getElementById('enable-image-filters')?.focus();
  });
}
export function SourceHealth({
  onReview,
  searchDraft,
}: {
  onReview(provider: string, id: string): void;
  searchDraft?: SearchDraftStatus | null;
}) {
  const ui = usePanora(),
    status = ui.snapshot?.status,
    reported = status?.providers || [],
    configuration = ui.liveConfiguration || ui.configuration;
  const [open, setOpen] = useState(false);
  const [countRefresh, setCountRefresh] = useState(0);
  const searches = new Map(configuration?.searches.map((search) => [search.id, search]));
  const wallhaven = reported.find((provider) => provider.id === 'wallhaven');
  const reportedSearches = new Map(wallhaven?.inputs.map((input) => [input.id, input]));
  const unreported = wallhaven?.omitted_inputs
    ? []
    : [...searches.values()].filter((search) => !reportedSearches.has(search.id));
  const providers: ProviderHealth[] = (
    unreported.length
      ? [
          ...reported.filter((provider) => provider.id !== 'wallhaven'),
          {
            id: 'wallhaven',
            enabled: unreported.some((search) => search.enabled),
            state: 'unreported',
            ...wallhaven,
            inputs: [
              ...(wallhaven?.inputs || []),
              ...unreported.map((search) => ({
                id: search.id,
                state: search.enabled ? 'unreported' : 'disabled',
              })),
            ],
          },
        ]
      : reported
  ).filter((provider) => provider.enabled && provider.state !== 'disabled');
  const revision = configuration?.revision;
  const active = open && ui.page === 'providers';
  const connection =
    active && ui.connected && !ui.blocked && revision === ui.configuration?.revision
      ? JSON.stringify([status?.instance_id, configuration?.effective.backend])
      : null;
  const countedSearches = [...searches.values()]
    .filter(
      ({ id, enabled }) => enabled && (!wallhaven?.omitted_inputs || reportedSearches.has(id)),
    )
    .map(({ id }) => ({ id, lastSuccess: reportedSearches.get(id)?.last_success }));
  const alpha = reported.find((provider) => provider.id === 'alpha-coders');
  const alphaChecks = (configuration?.inputs || [])
    .filter((input) => input.enabled && input.provider_id === 'alpha-coders')
    .map(({ id }) => ({
      id,
      alpha: true,
      lastSuccess: alpha?.inputs.find((row) => row.id === id)?.last_success,
    }));
  const counts = useSearchCounts(
    [...countedSearches, ...alphaChecks],
    revision,
    connection,
    countRefresh,
  );
  const activeDraft = active ? searchDraft : null;
  const draftInStatus =
    activeDraft?.id &&
    searches.has(activeDraft.id) &&
    providers.some(
      (provider) =>
        provider.id === 'wallhaven' &&
        provider.inputs.some((input) => input.id === activeDraft.id && input.state !== 'disabled'),
    );
  const [checking, setChecking] = useState(false),
    [notice, setNotice] = useState('');
  const checkingRef = useRef(false),
    refreshRef = useRef<HTMLButtonElement>(null);
  const reportedFailures = new Set(
    reported.flatMap((provider) =>
      provider.inputs.flatMap(({ id, failure }) =>
        failure ? [`${provider.id}/${id} [${failure.code}]: ${failure.message}`] : [],
      ),
    ),
  );
  const warnings = [
    ...playbackWarnings(status?.warnings),
    ...(status?.refresh_warnings || []).filter((warning) => !reportedFailures.has(warning)),
  ];
  const disabled = ui.busy || !ui.connected || ui.blocked;
  async function check() {
    if (checkingRef.current || ui.getState().busy) return;
    checkingRef.current = true;
    setChecking(true);
    setNotice('');
    try {
      const result = await ui.refresh();
      if (result?.connected) setCountRefresh((value) => value + 1);
      setNotice(
        result?.connected
          ? 'Status refreshed.'
          : 'Panora could not be reached. Your saved sources are kept; reconnect or review service controls in Settings.',
      );
    } finally {
      checkingRef.current = false;
      setChecking(false);
      requestAnimationFrame(() => {
        if (
          ui.getState().page === 'providers' &&
          (document.activeElement === document.body ||
            document.activeElement === refreshRef.current)
        )
          refreshRef.current?.focus();
      });
    }
  }
  return (
    <details
      id="source-troubleshooting"
      className="source-health"
      onToggle={(event) => setOpen(event.currentTarget.open)}
    >
      <summary>Source troubleshooting</summary>
      <div className="source-health-heading">
        <h2>Source status</h2>
        <Button
          ref={refreshRef}
          id="provider-refresh"
          className="outline"
          disabled={ui.busy || checking}
          onClick={() => void check()}
        >
          {checking ? 'Refreshing status…' : ui.connected ? 'Refresh status' : 'Reconnect'}
        </Button>
      </div>
      <p id="provider-state" className="subtext">
        {!ui.connected
          ? 'Disconnected · These are the last reported values. Reconnect to check current source health.'
          : status?.setup_required
            ? 'Add a folder or Wallhaven search, or enable a saved source to begin.'
            : status?.refreshing
              ? 'Checking for new images…'
              : 'Refresh status reads the latest source results.'}
      </p>
      <Notice id="provider-read-notice" hidden={!notice}>
        {notice}
      </Notice>
      <ul id="provider-list" className="provider-list">
        {!providers.length && (
          <li>
            {status?.setup_required
              ? 'No included sources. Add a folder or Wallhaven search above to get started.'
              : 'No source details have been reported yet.'}
          </li>
        )}
        {providers.map((provider) => (
          <li
            className="source-health-card"
            data-attention={Boolean(sourceAttention([provider], configuration))}
            key={provider.id}
          >
            <div className="source-card-heading">
              <h3>{providerLabel(provider.id, configuration)}</h3>
              <span className="source-state">
                {stateLabels[provider.state] || 'Status unavailable'}
              </span>
            </div>
            <Retries
              retries={provider.retries || []}
              provider={provider.id}
              label={providerLabel(provider.id, configuration)}
            />
            {!provider.inputs.length && !provider.omitted_inputs && (
              <p className="subtext">No inputs reported. Add a source above.</p>
            )}
            {provider.inputs.map((input) => {
              if (input.state === 'disabled') return null;
              const providerRetries = provider.retries || [];
              const retries = (input.retries || []).filter(
                (retry) =>
                  !providerRetries.some((providerRetry) => sameRetry(providerRetry, retry)),
              );
              const failure = input.failure;
              const matchingRetry =
                failure &&
                [...providerRetries, ...retries].find((retry) =>
                  sameFailure(failure, retry.failure),
                );
              const issue = matchingRetry ? undefined : failure;
              const next = input.next_refresh;
              const showNext =
                next &&
                ![...providerRetries, ...retries].some((retry) => retry.next_retry === next);
              const folder =
                provider.id === 'local'
                  ? configuration?.folders.find((item) => item.id === input.id)
                  : undefined;
              const search = provider.id === 'wallhaven' ? searches.get(input.id) : undefined;
              const external = configuration?.inputs?.find(
                (item) => item.provider_id === provider.id && item.id === input.id,
              );
              const name =
                external?.name ||
                folder?.name ||
                folder?.path.replace(/\/+$/, '').split('/').pop() ||
                search?.name ||
                search?.query ||
                (provider.id === 'local'
                  ? 'Wallpaper folder'
                  : provider.id === 'wallhaven'
                    ? 'Saved search'
                    : 'Saved source');
              return (
                <section className="input-health" key={input.id}>
                  <h4>{name}</h4>
                  {!matchingRetry && (
                    <p className="source-state">
                      {stateLabels[input.state] || 'Status unavailable'}
                    </p>
                  )}
                  {folder?.path && <p className="source-path">{folder.path}</p>}
                  {input.counts && (
                    <>
                      <p className="source-counts">
                        {input.counts.inspected} inspected in the latest check ·{' '}
                        {input.counts.known_eligible == null
                          ? 'Matching images not yet verified'
                          : `${input.counts.known_eligible} known eligible in this scope`}
                      </p>
                      <p className="subtext">
                        {input.counts.pages != null
                          ? `${input.counts.pages} ${input.counts.pages === 1 ? 'page' : 'pages'} · `
                          : ''}
                        Metadata from this check; original bytes may still need inspection.
                      </p>
                    </>
                  )}
                  {active && search?.enabled && (
                    <SavedSearchCount
                      result={counts?.get(search.id)?.result}
                      available={Boolean(connection)}
                    />
                  )}
                  {active && external?.enabled && provider.id === 'alpha-coders' && (
                    <SavedSearchCount
                      result={counts?.get(alphaCountKey(input.id))?.result}
                      available={Boolean(connection)}
                    />
                  )}
                  {activeDraft && search && search.id === activeDraft.id && (
                    <DraftSearchMatches
                      draft={activeDraft}
                      connection={connection}
                      revision={revision}
                    />
                  )}
                  {input.state === 'empty' && !input.failure && (
                    <p>
                      The check succeeded with no results.{' '}
                      {provider.id === 'local'
                        ? 'Review this folder and its subfolder depth.'
                        : 'Try broader search terms.'}
                    </p>
                  )}
                  {input.last_success && (
                    <p className="source-time">
                      Last successful check at {clock(input.last_success)}
                    </p>
                  )}
                  {showNext && <p className="source-time">Can check again at {clock(next)}</p>}
                  {issue && <p className="source-failure">{failureText(issue, provider.id)}</p>}
                  <Retries retries={retries} provider={provider.id} />
                  {issue && (
                    <details>
                      <summary>Check details</summary>
                      <p>
                        {issue.stage || 'Source check'} · {issue.code || 'unknown'}
                      </p>
                      {input.last_attempt && <p>Last attempt at {clock(input.last_attempt)}</p>}
                    </details>
                  )}
                  <div className="source-health-actions">
                    {['local', 'wallhaven'].includes(provider.id) && (
                      <Button
                        className="outline"
                        data-health-action="review"
                        disabled={disabled}
                        onClick={() => onReview(provider.id, input.id)}
                      >
                        {provider.id === 'local' ? 'Review folder' : 'Review search'}
                      </Button>
                    )}
                    {search?.enabled && configuration && (
                      <WallhavenSearchURL
                        key={`${status?.instance_id}/${search.id}/${configuration.revision}`}
                        id={search.id}
                        revision={configuration.revision}
                        disabled={disabled}
                        catalogURL={counts?.get(search.id)?.result.counts?.search_url}
                      />
                    )}
                    {input.failure?.code === 'filter_mismatch' && (
                      <Button
                        className="outline"
                        disabled={disabled}
                        onClick={() => onReview(provider.id, input.id)}
                      >
                        Review image rules
                      </Button>
                    )}
                  </div>
                </section>
              );
            })}
            {Boolean(provider.omitted_inputs) && (
              <p className="subtext">
                {provider.omitted_inputs} additional inputs are outside this status response.
              </p>
            )}
          </li>
        ))}
      </ul>
      {activeDraft && !draftInStatus && (
        <DraftSearchMatches draft={activeDraft} connection={connection} revision={revision} />
      )}
      <div id="provider-warnings">
        {warnings.length > 0 && (
          <details>
            <summary>Service notices</summary>
            {warnings.map((warning, index) => (
              <p key={`${warning}-${index}`}>{warning}</p>
            ))}
          </details>
        )}
      </div>
    </details>
  );
}

function WallhavenSearchURL({
  id,
  revision,
  disabled,
  catalogURL,
}: {
  id: string;
  revision: string;
  disabled: boolean;
  catalogURL?: string;
}) {
  const ui = usePanora();
  const [url, setURL] = useState('');
  const [notice, setNotice] = useState('');
  const [loading, setLoading] = useState(false);
  const field = useRef<HTMLInputElement>(null);

  async function show() {
    if (!url && catalogURL) {
      setURL(catalogURL);
      return;
    }
    setLoading(true);
    setNotice('');
    const result = await ui.request('CountSearchCandidates', [id, revision]);
    const value = result.counts?.search_url;
    if (value) setURL(value);
    else setNotice(result.error || 'The Wallhaven URL is unavailable.');
    setLoading(false);
  }

  async function copy() {
    try {
      await copyText(url);
      setNotice('Wallhaven URL copied.');
    } catch {
      field.current?.focus();
      field.current?.select();
      setNotice('Copy the selected URL.');
    }
  }

  return (
    <>
      <Button className="outline" disabled={disabled} pending={loading} onClick={() => void show()}>
        {loading ? 'Loading search URL…' : url ? 'Refresh Wallhaven URL' : 'Show Wallhaven URL'}
      </Button>
      {url && (
        <div className="source-search-url">
          <div className="source-search-url-field">
            <TextInput
              aria-label="Wallhaven search URL"
              onFocus={(event) => event.currentTarget.select()}
              ref={field}
              value={url}
              readOnly
            />
            <Button className="outline" onClick={() => void copy()}>
              Copy URL
            </Button>
          </div>
          <p className="subtext">Panora applies local eligibility checks after discovery.</p>
        </div>
      )}
      {notice && (
        <p className="source-search-url" role="status">
          {notice}
        </p>
      )}
    </>
  );
}
