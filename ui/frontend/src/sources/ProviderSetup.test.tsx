import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { App } from '../App';
import { ClientProvider } from '../client';
import { ImageSettingsProvider } from '../settings/ImageSettings';
import { configuration, installBridge } from '../test/fixtures';
import type { Configuration, ProviderEditorDescription } from '../types';
import fixture from '../../../../docs/providers/examples/editor/fixture-images.json';

async function setup() {
  const api = installBridge(),
    user = userEvent.setup();
  const config: Configuration = {
    ...configuration,
    folders: [],
    provider_editors: [fixture as ProviderEditorDescription],
    inputs: [],
  };
  api.Status.mockResolvedValue({
    connected: true,
    status: { instance_id: 'setup', setup_required: true },
  });
  api.Configuration.mockImplementation(async () => ({ configuration: structuredClone(config) }));
  render(
    <ClientProvider>
      <ImageSettingsProvider>
        <App />
      </ImageSettingsProvider>
    </ClientProvider>,
  );
  await user.click(await screen.findByRole('button', { name: 'Set up Fixture images in Sources' }));
  const editor = within(await screen.findByRole('region', { name: 'Source editor' }));
  return { api, user, config, editor };
}

it('keeps keyboard focus on the next value or input after removing chips', async () => {
  const { api, user, editor } = await setup();
  const input = editor.getByRole('combobox', { name: 'Tag' });
  await user.type(input, 'sky{Enter}blue{Enter}red{Enter}sun{Enter}');
  const remove = (value: string) => editor.getByRole('button', { name: 'Remove ' + value });
  remove('sky').focus();
  await user.keyboard('{Enter}');
  expect(remove('blue')).toHaveFocus();
  remove('red').focus();
  await user.keyboard(' ');
  expect(remove('sun')).toHaveFocus();
  api.SuggestProviderInput.mockClear();
  await user.keyboard('{Enter}');
  expect(input).toHaveFocus();
  expect(input).toHaveAttribute('aria-expanded', 'false');
  await user.keyboard('snow{Enter}');
  expect(remove('snow')).toBeVisible();
  expect(api.SuggestProviderInput).not.toHaveBeenCalled();
});

it('checks unnamed drafts, distinguishes unknown and partial counts, and warns about a disabled provider', async () => {
  const { api, user, config, editor } = await setup();
  const name = editor.getByRole('textbox', { name: 'Name' });
  const check = editor.getByRole('button', { name: 'Check results' });
  const save = editor.getByRole('button', { name: 'Add source' });
  expect(editor.getByText(/At least 1920 × 1080 pixels · any shape · inherited/)).toBeVisible();
  await user.clear(name);
  await user.click(check);
  expect(api.CountProviderMatches).not.toHaveBeenCalled();
  expect(editor.queryByText('Enter a source name.')).toBeNull();
  await user.type(editor.getByRole('textbox', { name: 'Image directory' }), '/test');
  await user.type(editor.getByRole('combobox', { name: 'Tag' }), 'sun{Enter}');
  api.CountProviderMatches.mockResolvedValueOnce({ count: 0, complete: false })
    .mockResolvedValueOnce({ count: 0, complete: true, unknown: 3 })
    .mockResolvedValueOnce({ count: 0, complete: true });
  for (let i = 0; i < 2; i++) {
    await user.click(check);
    expect(await editor.findByText('No matches confirmed yet')).toBeVisible();
    expect(editor.queryByText(/Try removing/)).toBeNull();
  }
  await user.click(check);
  const guidance = await editor.findByText('Try removing a value from Tag.');
  await user.click(save);
  await waitFor(() => expect(name).toHaveFocus());
  expect(api.AddProviderInput).not.toHaveBeenCalled();
  await user.type(name, 'Sunny');
  expect(guidance).toBeVisible();
  api.AddProviderInput.mockImplementation(async (edit) => {
    config.inputs = [
      {
        name: 'Sunny',
        id: 'saved',
        enabled: false,
        input_enabled: true,
        provider_id: fixture.id,
        values: edit.values!,
      },
    ];
    return { configuration: structuredClone(config) };
  });
  await user.click(save);
  expect(await screen.findByText(/Its provider is disabled. Enable the provider/)).toBeVisible();
  expect(api.Action).not.toHaveBeenCalled();
});
