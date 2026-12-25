import { useEffect } from 'react';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it, vi } from 'vitest';
import { ClientProvider, usePanora } from '../client';
import { OnboardingProvider } from '../onboarding/Onboarding';
import { configuration, installBridge } from '../test/fixtures';
import type { Configuration, ProviderEditorDescription, ProviderMatchResult } from '../types';
import { SourcesScreen } from './SourcesScreen';
import first from '../../../../docs/providers/examples/editor/fixture-images.json';
import second from '../../../../docs/providers/examples/editor/fixture-album.json';

function Harness() {
  const { navigate, reload } = usePanora();
  useEffect(() => navigate('providers'), [navigate]);
  return (
    <OnboardingProvider>
      <button onClick={() => void reload()}>Review configuration</button>
      <SourcesScreen />
    </OnboardingProvider>
  );
}

const rule = { min_width: 5120, min_height: 1440, ratio: '32:9', ratio_presets: [] };
const providers = [
  first,
  second,
  {
    id: 'invalid-fixture',
    name: 'Broken fixture',
    editor_error: 'Install a provider with editor version 1.',
  },
] as ProviderEditorDescription[];

it('opens two manifest layouts and isolates an unsupported provider editor', async () => {
  const api = installBridge();
  const user = userEvent.setup();
  let config: Configuration = {
    ...structuredClone(configuration),
    rules: { ...rule, max_depth: 3 },
    provider_editors: providers,
    inputs: [],
  };
  api.Configuration.mockImplementation(async () => ({ configuration: structuredClone(config) }));
  api.AddProviderInput.mockImplementation(async (edit) => {
    config = {
      ...config,
      revision: 'fixture-saved',
      inputs: [
        {
          id: 'fixture-input',
          provider_id: edit.provider_id,
          name: edit.name!,
          input_enabled: true,
          enabled: true,
          values: edit.values!,
          image_rules: edit.image_rules,
          effective_rules: edit.image_rules || rule,
        },
      ],
    };
    return { configuration: structuredClone(config) };
  });
  api.SuggestProviderInput.mockResolvedValueOnce({ values: ['forest'], counts: [123] });

  render(
    <ClientProvider>
      <Harness />
    </ClientProvider>,
  );
  const trigger = screen.getByRole('button', { name: 'Add source options' });
  await waitFor(() => expect(trigger).toBeEnabled());
  const add = async (name: string) => {
    await user.click(trigger);
    await user.click(screen.getByRole('button', { name }));
    return within(screen.getByRole('region', { name: 'Source editor' }));
  };
  let editor = await add('Broken fixture');
  expect(editor.getByRole('alert')).toHaveTextContent('Install a provider with editor version 1.');
  await user.click(editor.getByRole('button', { name: 'Close' }));

  editor = await add('Fixture album');
  expect(editor.getByRole('group', { name: 'Presentation preferences' })).toBeVisible();
  expect(editor.queryByRole('spinbutton', { name: 'Album size' })).toBeNull();
  expect(editor.getByRole('textbox', { name: 'Album directory' })).toBeVisible();
  await user.click(editor.getByRole('checkbox', { name: 'Shuffle order' }));
  expect(editor.getByRole('spinbutton', { name: 'Album size' })).toHaveValue(12);
  await user.click(editor.getByRole('button', { name: 'Cancel' }));
  expect(api.AddProviderInput).not.toHaveBeenCalled();

  editor = await add('Fixture images');
  expect(editor.getByRole('group', { name: 'Location' })).toBeVisible();
  expect(editor.queryByRole('textbox', { name: 'Featured caption' })).toBeNull();
  await user.type(editor.getByRole('textbox', { name: 'Image directory' }), '/photos');
  await user.selectOptions(editor.getByRole('combobox', { name: 'Album' }), 'featured');
  await user.type(editor.getByRole('textbox', { name: 'Featured caption' }), 'Clouds');
  expect(editor.queryByRole('checkbox', { name: /suggestions/i })).toBeNull();
  expect(api.SuggestProviderInput).not.toHaveBeenCalled();
  const tag = editor.getByRole('combobox', { name: 'Tag' });
  await user.type(tag, 'fo');
  await editor.findByRole('option', { name: 'forest 123 total' });
  await user.keyboard('{ArrowDown}{Enter}');
  expect(editor.getByRole('button', { name: 'Remove forest' })).toBeVisible();
  expect(api.SuggestProviderInput).toHaveBeenCalledTimes(1);
  expect(api.SuggestProviderInput).toHaveBeenCalledWith({
    provider_id: 'fixture-images',
    field: 'tags',
    prefix: 'fo',
    limit: 10,
  });
  let finishStale: (value: { values: string[]; counts: number[] }) => void = () => {};
  api.SuggestProviderInput.mockReturnValueOnce(
    new Promise((resolve) => {
      finishStale = resolve;
    }),
  );
  await user.type(tag, 'old');
  await waitFor(() =>
    expect(api.SuggestProviderInput).toHaveBeenLastCalledWith(
      expect.objectContaining({ prefix: 'old' }),
    ),
  );
  await user.clear(tag);
  api.SuggestProviderInput.mockResolvedValueOnce({ values: ['forest', 'lake'], counts: [74, 0] });
  await user.type(tag, 'la');
  await editor.findByRole('option', { name: 'lake 0 total' });
  await act(async () => finishStale({ values: ['lake'], counts: [85] }));
  expect(editor.getByRole('option', { name: 'lake 0 total' })).toBeVisible();
  await user.keyboard('{Escape}');
  expect(tag).toHaveFocus();
  expect(editor.queryByRole('listbox')).toBeNull();
  await user.keyboard('{Enter}');
  expect(editor.getByRole('button', { name: 'Remove la' })).toBeVisible();

  const mode = editor.getByRole('combobox', { name: 'Filter settings' });
  expect(mode).toHaveValue('inherit');
  await user.selectOptions(mode, 'custom');
  await user.clear(editor.getByRole('spinbutton', { name: 'Minimum width (pixels)' }));
  await user.type(editor.getByRole('spinbutton', { name: 'Minimum width (pixels)' }), '3840');
  await user.click(editor.getByRole('button', { name: 'Add source' }));
  expect(api.AddProviderInput).toHaveBeenCalledWith(
    expect.objectContaining({
      provider_id: 'fixture-images',
      values: { root: '/photos', album: 'featured', caption: 'Clouds', tags: ['forest', 'la'] },
      image_rules: { ...rule, min_width: 3840 },
    }),
  );
  await user.click(
    await screen.findByRole('button', { name: 'Edit Fixture images Fixture images' }),
  );
  editor = within(screen.getByRole('region', { name: 'Source editor' }));
  expect(editor.getByRole('spinbutton', { name: 'Minimum width (pixels)' })).toHaveValue(3840);
  expect(editor.getByRole('textbox', { name: 'Featured caption' })).toHaveValue('Clouds');
  expect(editor.queryByText('Preview source matches')).toBeNull();
  const details = editor.getByText('Downloaded images');
  expect(details.closest('details')).not.toHaveAttribute('open');
  await user.click(details);
  await user.click(editor.getByRole('button', { name: 'Check downloaded images' }));
  expect(await editor.findByText(/1 file passed, 0 failed, 0 not checked/)).toBeVisible();
  expect(api.CountProviderMatches).not.toHaveBeenCalled();
  api.SuggestProviderInput.mockResolvedValueOnce({ values: ['river'] });
  await user.type(editor.getByRole('combobox', { name: 'Tag' }), 'ri');
  expect(await editor.findByRole('option', { name: 'river' })).toBeVisible();
  await user.selectOptions(editor.getByRole('combobox', { name: 'Filter settings' }), 'inherit');
  expect(editor.getByRole('button', { name: 'Check results' })).toBeDisabled();
  expect(editor.getByRole('button', { name: 'Save' })).toBeDisabled();
  expect(editor.getByText(/Press Enter in Tag/)).toBeVisible();
  await user.clear(editor.getByRole('combobox', { name: 'Tag' }));
  await user.click(editor.getByRole('button', { name: 'Check results' }));
  expect(api.CountProviderMatches).toHaveBeenCalledWith(
    {
      revision: 'fixture-saved',
      provider_id: 'fixture-images',
      settings: { root: '/photos', album: 'featured', caption: 'Clouds', tags: ['forest', 'la'] },
    },
    expect.any(String),
  );
  expect(await editor.findByText('0 wallpapers match your filters')).toBeVisible();
  expect(editor.queryByRole('img')).toBeNull();
  expect(api.UpdateProviderInput).not.toHaveBeenCalled();
  await user.click(editor.getByRole('button', { name: 'Save' }));
  expect(api.UpdateProviderInput).toHaveBeenCalledWith(
    expect.objectContaining({
      provider_id: 'fixture-images',
      id: 'fixture-input',
      revision: 'fixture-saved',
      inherit_rules: true,
    }),
  );
});

it('checks the unsaved provider draft on request and discards stale counts and previews', async () => {
  const api = installBridge();
  const user = userEvent.setup();
  api.Configuration.mockResolvedValue({
    configuration: {
      ...structuredClone(configuration),
      rules: { ...rule, max_depth: 2 },
      provider_editors: providers,
      inputs: [],
    },
  });
  render(
    <ClientProvider>
      <Harness />
    </ClientProvider>,
  );
  const trigger = screen.getByRole('button', { name: 'Add source options' });
  await waitFor(() => expect(trigger).toBeEnabled());
  await user.click(trigger);
  await user.click(screen.getByRole('button', { name: 'Fixture images' }));
  const editor = within(screen.getByRole('region', { name: 'Source editor' }));
  const check = editor.getByRole('button', { name: 'Check results' });
  const root = editor.getByRole('textbox', { name: 'Image directory' });
  expect(editor.queryByText('Downloaded images')).toBeNull();
  await user.click(check);
  await waitFor(() => expect(root).toHaveFocus());
  expect(root).toHaveAccessibleDescription('Enter a value.');
  await user.type(root, '/draft');
  await user.selectOptions(editor.getByRole('combobox', { name: 'Filter settings' }), 'custom');
  const width = editor.getByRole('spinbutton', { name: 'Minimum width (pixels)' });
  await user.clear(width);
  await user.click(check);
  await waitFor(() => expect(width).toHaveFocus());
  await user.type(width, '3840');
  expect(api.CountProviderMatches).not.toHaveBeenCalled();

  const cancel = editor.getByRole('button', { name: 'Cancel' });
  const save = editor.getByRole('button', { name: 'Add source' });
  const samples = Array.from({ length: 6 }, (_, i) => ({
    title: 'Cliff ' + (i + 1),
    width: 5120,
    height: 1440,
    thumbnail: 'data:image/jpeg;base64,AA==',
  }));
  let finish: (data: ProviderMatchResult) => void = () => {};
  api.CountProviderMatches.mockReturnValueOnce(
    new Promise((resolve) => {
      finish = resolve;
    }),
  );
  await user.click(check);
  expect(check).toHaveAttribute('aria-disabled', 'true');
  expect(api.CountProviderMatches).toHaveBeenCalledWith(
    {
      revision: 'reviewed',
      provider_id: 'fixture-images',
      settings: { root: '/draft', album: 'all', tags: [] },
      image_rules: { ...rule, min_width: 3840 },
    },
    expect.any(String),
  );
  await user.type(root, 's');
  await user.keyboard('{Backspace}');
  await act(async () => finish({ count: 999, complete: true, samples }));
  expect(editor.queryByText(/999 wallpapers/)).toBeNull();
  expect(editor.queryByRole('img')).toBeNull();
  expect(check).toBeEnabled();
  api.CountProviderMatches.mockResolvedValueOnce({
    count: 7,
    complete: false,
    unknown: 2,
    samples,
  });
  await user.click(check);
  expect(await editor.findByText('At least 7 wallpapers match your filters')).toBeVisible();
  expect(editor.getByText(/2 more could not be checked/)).toBeVisible();
  expect(editor.getAllByRole('img')).toHaveLength(3);
  expect(editor.getByRole('button', { name: 'Add source' })).toBe(save);
  expect(editor.getByRole('button', { name: 'Cancel' })).toBe(cancel);
  expect(editor.getByRole('img', { name: 'Cliff 1' })).toHaveAttribute('src', samples[0].thumbnail);
  expect(editor.getByText('Cliff 1')).toBeVisible();
  expect(editor.getAllByText('5120 × 1440')).toHaveLength(3);
  await user.click(editor.getByRole('button', { name: 'Show more previews' }));
  expect(editor.getAllByRole('img')).toHaveLength(6);
  expect(editor.getByRole('button', { name: 'Show fewer previews' })).toHaveFocus();
  await user.tab();
  expect(cancel).toHaveFocus();
  await user.tab();
  expect(save).toHaveFocus();
  await user.tab({ shift: true });
  expect(cancel).toHaveFocus();
  expect(api.CountProviderMatches).toHaveBeenCalledTimes(2);
  await user.clear(width);
  expect(editor.queryByText(/7 wallpapers/)).toBeNull();
  expect(editor.queryByRole('img')).toBeNull();
  expect(api.AddProviderInput).not.toHaveBeenCalled();
  expect(api.RulePreview).not.toHaveBeenCalled();
  expect(api.Action).not.toHaveBeenCalled();
});

it('shows popular tags on focus and clearing, without reopening after selection', async () => {
  const api = installBridge();
  api.Configuration.mockResolvedValue({
    configuration: { ...structuredClone(configuration), provider_editors: providers, inputs: [] },
  });
  api.SuggestProviderInput.mockResolvedValue({ values: ['sky', 'sea'], counts: [89, 44] });
  render(
    <ClientProvider>
      <Harness />
    </ClientProvider>,
  );
  const trigger = screen.getByRole('button', { name: 'Add source options' });
  await waitFor(() => expect(trigger).toBeEnabled());
  const user = userEvent.setup();
  await user.click(trigger);
  await user.click(screen.getByRole('button', { name: 'Fixture images' }));
  const editor = within(screen.getByRole('region', { name: 'Source editor' }));
  const tag = editor.getByRole('combobox', { name: 'Tag' });
  vi.useFakeTimers();
  const settle = () =>
    act(async () => {
      await vi.advanceTimersByTimeAsync(200);
    });
  try {
    act(() => tag.focus());

    await settle();
    expect(api.SuggestProviderInput).toHaveBeenCalledWith({
      provider_id: 'fixture-images',
      field: 'tags',
      prefix: '',
      limit: 10,
    });
    expect(editor.getByRole('option', { name: 'sky 89 total', selected: false })).toBeVisible();
    expect(tag).toHaveValue('');
    fireEvent.change(tag, { target: { value: 's' } });
    await settle();
    expect(api.SuggestProviderInput).toHaveBeenCalledTimes(1);
    expect(editor.queryByRole('listbox')).toBeNull();
    fireEvent.change(tag, { target: { value: '' } });
    await settle();
    fireEvent.click(editor.getByRole('option', { name: 'sky 89 total' }));
    await settle();
    expect(editor.getByRole('button', { name: 'Remove sky' })).toBeVisible();
    expect(api.SuggestProviderInput).toHaveBeenCalledTimes(2);
    expect(editor.queryByRole('listbox')).toBeNull();
    expect(tag).toHaveFocus();
    fireEvent.keyDown(tag, { key: 'ArrowDown' });
    await settle();
    expect(editor.getByRole('option', { name: 'sea 44 total' })).toBeVisible();
    fireEvent.keyDown(tag, { key: 'Escape' });
    expect(tag).toHaveFocus();
    expect(editor.queryByRole('listbox')).toBeNull();
    api.SuggestProviderInput.mockRejectedValueOnce(new Error('Unsupported empty prefix'));
    fireEvent.click(tag);
    await settle();
    expect(editor.queryByRole('listbox')).toBeNull();
    fireEvent.change(tag, { target: { value: 'cloud' } });
    fireEvent.keyDown(tag, { key: 'Enter' });
    expect(editor.getByRole('button', { name: 'Remove cloud' })).toBeVisible();
  } finally {
    vi.useRealTimers();
  }
});

it('connects Alpha Coders and checks approved tags before saving a source', async () => {
  const api = installBridge();
  const user = userEvent.setup();
  const input = {
    name: 'Alpha Coders',
    id: 'alpha-test',
    provider_id: 'alpha-coders',
    enabled: true,
    input_enabled: true,
    values: {},
  };
  const config: Configuration = {
    ...structuredClone(configuration),
    provider_editors: [
      { id: 'alpha-coders', name: 'Alpha Coders', editor: { version: 1, groups: [] } },
    ],
    inputs: [],
  };
  api.Configuration.mockResolvedValue({ configuration: config });
  api.AddProviderInput.mockResolvedValue({ configuration: { ...config, inputs: [input] } });
  api.AlphaCoders.mockImplementation(async (query) => {
    if (query.action === 'connect') return { connected: true };
    if (query.action === 'tags')
      return { connected: true, tags: [{ id: 1, name: 'Abstract', wallpaper_count: 100 }] };
    if (query.action === 'check')
      return {
        connected: true,
        check: {
          count: 8,
          scopes: [{ name: 'Abstract', count: 8, pages: 1, more: false }],
          samples: [],
        },
      };
    return { connected: false };
  });
  render(
    <ClientProvider>
      <Harness />
    </ClientProvider>,
  );
  const trigger = screen.getByRole('button', { name: 'Add source options' });
  await waitFor(() => expect(trigger).toBeEnabled());
  await user.click(trigger);
  await user.click(screen.getByRole('button', { name: 'Alpha Coders' }));
  const editor = within(screen.getByRole('region', { name: 'Source editor' }));
  const key = await editor.findByLabelText('Personal API key');
  expect(key).toHaveAttribute('type', 'password');
  await user.type(key, 'test-key');
  await user.click(editor.getByRole('button', { name: 'Connect' }));
  await user.type(await editor.findByRole('combobox', { name: 'Add an Alpha Coders tag' }), 'abs');
  expect(await editor.findByRole('option', { name: /Abstract.*100 total/ })).toBeVisible();
  await user.keyboard('{ArrowDown}{Enter}');
  await user.tab({ shift: true });
  expect(editor.getByRole('button', { name: 'Remove Abstract' })).toHaveFocus();
  await user.keyboard('{Enter}');
  expect(editor.getByRole('combobox', { name: 'Add an Alpha Coders tag' })).toHaveFocus();
  await user.keyboard('abs');
  await editor.findByRole('option', { name: /Abstract.*100 total/ });
  await user.keyboard('{ArrowDown}{Enter}');
  await user.selectOptions(editor.getByLabelText('Filter settings'), 'custom');
  await user.selectOptions(editor.getByLabelText('Minimum resolution'), '2560x720');
  await user.selectOptions(editor.getByLabelText('Aspect ratio'), 'monitor-similar');
  const tolerance = editor.getByLabelText(/Aspect ratio tolerance/);
  await user.clear(tolerance);
  await user.type(tolerance, '10');
  await user.click(editor.getByRole('button', { name: 'Check results' }));
  expect(await editor.findByText('8 candidates found')).toBeVisible();
  expect(api.CountProviderMatches).not.toHaveBeenCalled();
  expect(editor.getByText('Abstract · 8')).toBeVisible();
  await user.click(editor.getByRole('button', { name: 'Add source' }));
  expect(api.AddProviderInput).toHaveBeenCalledWith(
    expect.objectContaining({
      provider_id: 'alpha-coders',
      values: { tags: [{ id: 1, name: 'Abstract' }] },
      image_rules: expect.objectContaining({
        min_width: 2560,
        min_height: 720,
        ratio: 'monitor-similar',
        ratio_tolerance_percent: 10,
      }),
    }),
  );
  expect(JSON.stringify(api.AddProviderInput.mock.calls)).not.toContain('test-key');
});

it('shows the count before previews and cancels on edit and unmount', async () => {
  const api = installBridge();
  const user = userEvent.setup();
  api.Configuration.mockResolvedValue({
    configuration: { ...structuredClone(configuration), provider_editors: providers, inputs: [] },
  });
  api.CountProviderMatches.mockResolvedValue({
    count: 1,
    complete: true,
    sample_token: 'preview-ticket',
  });
  let finish: () => void = () => {};
  api.ProviderSamples.mockImplementation(
    () =>
      new Promise((resolve) => {
        finish = () =>
          resolve({
            samples: [
              {
                title: 'Late preview',
                width: 1920,
                height: 1080,
                thumbnail: 'data:image/jpeg;base64,AA==',
              },
            ],
          });
      }),
  );
  const view = render(
    <ClientProvider>
      <Harness />
    </ClientProvider>,
  );
  const trigger = screen.getByRole('button', { name: 'Add source options' });
  await waitFor(() => expect(trigger).toBeEnabled());
  await user.click(trigger);
  await user.click(screen.getByRole('button', { name: 'Fixture images' }));
  const editor = within(screen.getByRole('region', { name: 'Source editor' }));
  const root = editor.getByRole('textbox', { name: 'Image directory' });
  await user.type(root, '/draft');
  const check = editor.getByRole('button', { name: 'Check results' });
  await user.click(check);
  expect(await editor.findByText('1 wallpaper matches your filters')).toBeVisible();
  const first = api.CountProviderMatches.mock.calls[0][1];
  expect(api.ProviderSamples).toHaveBeenCalledWith('preview-ticket', first);
  await user.type(root, 's');
  expect(api.CancelProviderCount).toHaveBeenCalledWith(first);
  await act(async () => finish());
  expect(editor.queryByText('Late preview')).toBeNull();
  expect(editor.queryByText('1 wallpaper matches your filters')).toBeNull();
  await user.click(check);
  expect(await editor.findByText('1 wallpaper matches your filters')).toBeVisible();
  const second = api.CountProviderMatches.mock.calls[1][1];
  expect(second).not.toBe(first);
  view.unmount();
  expect(api.CancelProviderCount).toHaveBeenLastCalledWith(second);
  await act(async () => finish());
});
