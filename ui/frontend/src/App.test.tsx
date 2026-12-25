import { act, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, test, vi } from 'vitest';
import { App } from './App';
import { ClientProvider } from './client';
import { ImageSettingsProvider } from './settings/ImageSettings';
import { configuration, installBridge, snapshot } from './test/fixtures';

test('About opens from the keyboard while stopped and copies the exact package version', async () => {
  const api = installBridge();
  const user = userEvent.setup();
  const clipboard = vi.fn(async () => true);
  Object.defineProperty(window, 'runtime', {
    configurable: true,
    value: { ClipboardSetText: clipboard },
  });
  api.Status.mockResolvedValue({ connected: false, code: 'service_unavailable' });
  api.BuildIdentity.mockResolvedValue({
    version: '0.6.2',
    arch_package: 'r180.29d3cf859c4b-1',
    revision: '29d3cf859c4b',
    development: false,
  });
  try {
    render(
      <ClientProvider>
        <ImageSettingsProvider>
          <App />
        </ImageSettingsProvider>
      </ClientProvider>,
    );
    await screen.findByRole('alert');
    screen.getByRole('button', { name: 'Settings' }).focus();
    await user.keyboard('{Enter}');
    await user.tab();
    expect(screen.getByRole('button', { name: 'About Panora' })).toHaveFocus();
    await user.keyboard('{Enter}');
    expect(screen.getByRole('heading', { name: 'About Panora' })).toHaveFocus();
    expect(await screen.findByText('r180.29d3cf859c4b-1')).toBeVisible();
    expect(screen.getByText('0.6.2')).toBeVisible();
    expect(screen.queryByText('Development build')).toBeNull();
    await user.click(screen.getByRole('button', { name: 'Copy version details' }));
    expect(clipboard).toHaveBeenCalledWith(
      'Panora\nVersion: 0.6.2\nArch package: r180.29d3cf859c4b-1\nSource revision: 29d3cf859c4b',
    );
    expect(await screen.findByText('Version details copied.')).toBeVisible();
    expect(api.ServiceCommand).not.toHaveBeenCalled();
  } finally {
    Reflect.deleteProperty(window, 'runtime');
  }
});

test('cold and warm native About launches use the same development identity', async () => {
  const api = installBridge();
  const user = userEvent.setup();
  api.TakeAboutRequest.mockResolvedValueOnce(true);
  api.BuildIdentity.mockResolvedValue({ development: true, revision: '29d3cf859c4b (modified)' });
  render(
    <ClientProvider>
      <ImageSettingsProvider>
        <App />
      </ImageSettingsProvider>
    </ClientProvider>,
  );
  expect(await screen.findByRole('heading', { name: 'About Panora' })).toHaveFocus();
  expect(await screen.findByText('Development build')).toBeVisible();
  expect(screen.getByText('29d3cf859c4b (modified)')).toBeVisible();
  await user.click(screen.getByRole('button', { name: 'Back to Settings' }));
  api.TakeAboutRequest.mockResolvedValueOnce(true);
  act(() => {
    window.dispatchEvent(new Event('panora:launch-about'));
  });
  expect(await screen.findByRole('heading', { name: 'About Panora' })).toHaveFocus();
  await user.click(screen.getByRole('button', { name: 'Back to Settings' }));
  act(() => {
    window.dispatchEvent(new Event('panora:open-about'));
  });
  expect(screen.getByRole('heading', { name: 'About Panora' })).toHaveFocus();
});

test('the native Settings command opens Settings and focuses its heading', () => {
  const api = installBridge();
  render(
    <ClientProvider>
      <ImageSettingsProvider>
        <App />
      </ImageSettingsProvider>
    </ClientProvider>,
  );
  act(() => {
    window.dispatchEvent(new Event('panora:open-settings'));
  });
  expect(screen.getByRole('heading', { name: 'Settings', level: 1 })).toHaveFocus();
  expect(api.Action).not.toHaveBeenCalled();
});

test('keyboard navigation reaches source setup, cancels its draft and enters settings without changing wallpapers', async () => {
  const api = installBridge(),
    user = userEvent.setup();
  api.PickFolder.mockResolvedValue({ name: 'Keyboard folder', path: '/Pictures/Keyboard folder' });
  render(
    <ClientProvider>
      <ImageSettingsProvider>
        <App />
      </ImageSettingsProvider>
    </ClientProvider>,
  );
  await waitFor(() => expect(screen.getByRole('button', { name: 'Next wallpaper' })).toBeEnabled());
  await user.tab();
  expect(screen.getByRole('button', { name: 'Now' })).toHaveFocus();
  await user.tab();
  expect(screen.getByRole('button', { name: 'Sources' })).toHaveFocus();
  await user.keyboard('{Enter}');
  expect(screen.getByRole('heading', { name: 'Sources', level: 1 })).toHaveFocus();
  await user.tab();
  expect(screen.getByRole('button', { name: 'Add source options' })).toHaveFocus();
  await user.keyboard('{Enter}');
  expect(screen.getByRole('button', { name: 'Add source options' })).toHaveAttribute(
    'aria-expanded',
    'true',
  );
  await user.tab();
  expect(screen.getByRole('button', { name: 'Folder' })).toHaveFocus();
  await user.keyboard('{Enter}');
  expect(screen.getByRole('textbox', { name: 'Folder path' })).toHaveFocus();
  await user.tab();
  expect(screen.getByRole('button', { name: 'Browse…' })).toHaveFocus();
  await user.keyboard('{Enter}');
  await waitFor(() =>
    expect(screen.getByRole('textbox', { name: 'Folder path' })).not.toHaveValue(''),
  );
  await user.keyboard('{Escape}');
  expect(screen.getByRole('button', { name: 'Keep editing' })).toHaveFocus();
  const discard = screen.getByRole('button', { name: 'Discard changes' });
  await user.tab();
  expect(discard).toHaveFocus();
  await user.keyboard('{Enter}');
  await waitFor(() =>
    expect(screen.getByRole('button', { name: 'Add source options' })).toHaveFocus(),
  );
  await user.tab({ shift: true });
  expect(screen.getByRole('button', { name: 'Settings' })).toHaveFocus();
  await user.keyboard('{Enter}');
  expect(screen.getByRole('heading', { name: 'Settings', level: 1 })).toHaveFocus();
  await user.tab();
  expect(screen.getByRole('button', { name: 'About Panora' })).toHaveFocus();
  await user.tab();
  expect(screen.getByText('Background service', { selector: 'summary' })).toHaveFocus();
  expect(api.PickFolder).toHaveBeenCalledOnce();
  expect(api.AddFolderSettings).not.toHaveBeenCalled();
  expect(api.UpdateConfiguration).not.toHaveBeenCalled();
  expect(api.Action).not.toHaveBeenCalled();
});

test('reveals the whole folder field when WebKit only scrolls its caret into view', async () => {
  installBridge();
  const user = userEvent.setup();
  render(
    <ClientProvider>
      <ImageSettingsProvider>
        <App />
      </ImageSettingsProvider>
    </ClientProvider>,
  );
  await user.click(screen.getByRole('button', { name: 'Sources' }));
  await user.click(await screen.findByRole('button', { name: /Edit Folder Wallpapers/ }));
  const field = screen.getByRole('textbox', { name: 'Folder path' });
  vi.spyOn(field, 'getBoundingClientRect').mockReturnValue(
    new DOMRect(41, window.innerHeight - 25, 433, 34),
  );
  field.scrollIntoView = vi.fn();
  await user.tab();
  expect(field).toHaveFocus();
  await waitFor(() =>
    expect(field.scrollIntoView).toHaveBeenCalledWith({ block: 'center', behavior: 'instant' }),
  );
});

test('opens picture fit from the wallpaper menu and frames the current image without applying it', async () => {
  const api = installBridge();
  const original = await api.Status();
  api.Status.mockResolvedValue({
    ...original,
    status: {
      ...original.status,
      warnings: [
        'Skipping /Pictures/old.png: filter: decoded image does not match current image rules',
        'local: filter: decoded image does not match current image rules',
      ],
    },
  });
  const user = userEvent.setup();
  render(
    <ClientProvider>
      <ImageSettingsProvider>
        <App />
      </ImageSettingsProvider>
    </ClientProvider>,
  );
  await screen.findByRole('img', { name: 'Wallpaper: coast.jpg' });
  expect(screen.queryByText(/does not match current image rules/)).not.toBeInTheDocument();
  await user.click(screen.getByLabelText('Image actions'));
  await user.click(screen.getByRole('button', { name: 'Picture settings' }));
  await waitFor(() => expect(screen.getByRole('heading', { name: 'Picture fit' })).toHaveFocus());
  const framed = await screen.findByRole('img', { name: 'Estimated wallpaper placement' });
  const fit = screen.getByRole('combobox', { name: 'Fit' });
  await user.selectOptions(fit, 'auto');
  expect(Number.parseFloat(framed.style.width)).toBeCloseTo((1920 / 3024) * 100);
  await user.selectOptions(fit, 'crop');
  expect(framed).toHaveStyle({ objectFit: 'cover' });
  expect(api.Action).not.toHaveBeenCalled();
  expect(api.UpdateConfiguration).not.toHaveBeenCalled();
});

test('the complete app preserves image drafts across navigation and a folder save with a new revision', async () => {
  const api = installBridge();
  const saved = structuredClone(configuration);
  saved.revision = 'folder-saved';
  saved.folders.push({ ...saved.folders[0], id: 'picked', name: 'Picked', path: '/Picked' });
  api.PickFolder.mockResolvedValue({ name: 'Picked', path: '/Picked' });
  api.AddFolderSettings.mockImplementation(async () => {
    api.Configuration.mockResolvedValue({ configuration: saved });
    return { configuration: saved };
  });
  const user = userEvent.setup();
  render(
    <ClientProvider>
      <ImageSettingsProvider>
        <App />
      </ImageSettingsProvider>
    </ClientProvider>,
  );
  const nav = within(screen.getByRole('navigation', { name: 'Main navigation' }));
  await waitFor(() => expect(screen.getByRole('button', { name: 'Next wallpaper' })).toBeEnabled());
  await user.click(screen.getByRole('button', { name: 'Settings' }));
  expect(screen.getByRole('heading', { name: 'Settings', level: 1 })).toHaveFocus();
  await user.click(screen.getByText('Image filters', { selector: 'summary' }));
  await user.selectOptions(screen.getByLabelText('Minimum resolution'), 'custom');
  const width = screen.getByRole('spinbutton', { name: 'Minimum width (pixels)' });
  await user.clear(width);
  await user.type(width, '2048');
  await user.click(nav.getByRole('button', { name: 'Sources' }));
  await waitFor(() =>
    expect(screen.getByRole('button', { name: 'Add source options' })).toBeEnabled(),
  );
  await user.click(screen.getByRole('button', { name: 'Add source options' }));
  await user.click(screen.getByRole('button', { name: 'Folder' }));
  await user.click(screen.getByRole('button', { name: 'Browse…' }));
  await user.click(await screen.findByRole('button', { name: 'Add source' }));
  await waitFor(() => expect(api.AddFolderSettings).toHaveBeenCalledOnce());
  await waitFor(() =>
    expect(screen.queryByRole('button', { name: 'Add source' })).not.toBeInTheDocument(),
  );
  await user.click(screen.getByRole('button', { name: 'Settings' }));
  expect(screen.getByRole('spinbutton', { name: 'Minimum width (pixels)' })).toHaveValue(2048);
  const form = document.getElementById('rules-form')!;
  await user.click(within(form).getByRole('button', { name: 'Save changes' }));
  await waitFor(() =>
    expect(api.UpdateConfiguration).toHaveBeenCalledWith({
      revision: 'folder-saved',
      min_width: 2048,
    }),
  );
  await user.click(nav.getByRole('button', { name: 'History' }));
  expect(screen.getByRole('heading', { name: 'History', level: 1 })).toHaveFocus();
  expect(await screen.findByRole('button', { name: 'Display again: coast.jpg' })).toBeEnabled();
});

test('the global settings recovery action explicitly reloads a failed initial read and unblocks saving', async () => {
  const api = installBridge(),
    user = userEvent.setup();
  api.Configuration.mockResolvedValue({
    code: 'config_invalid',
    error: 'Saved document could not be read.',
  });
  render(
    <ClientProvider>
      <ImageSettingsProvider>
        <App />
      </ImageSettingsProvider>
    </ClientProvider>,
  );
  await waitFor(() =>
    expect(screen.getByRole('button', { name: 'Reload settings' })).toBeEnabled(),
  );
  expect(screen.getByRole('alert')).toHaveTextContent('Settings could not be loaded');
  expect(screen.queryByRole('button', { name: 'Refresh' })).not.toBeInTheDocument();
  api.Configuration.mockResolvedValue({ configuration: structuredClone(configuration) });
  await user.click(screen.getByRole('button', { name: 'Reload settings' }));
  await waitFor(() => expect(screen.queryByRole('alert')).not.toBeInTheDocument());
  await waitFor(() =>
    expect(screen.getByRole('heading', { name: 'Wallpaper', level: 1 })).toHaveFocus(),
  );
  await user.click(screen.getByRole('button', { name: 'Settings' }));
  await user.click(screen.getByText('Image filters', { selector: 'summary' }));
  await user.selectOptions(screen.getByLabelText('Minimum resolution'), 'custom');
  const width = screen.getByRole('spinbutton', { name: 'Minimum width (pixels)' });
  await user.clear(width);
  await user.type(width, '2048');
  const updated = structuredClone(configuration);
  updated.revision = 'saved-after-recovery';
  updated.rules.min_width = 2048;
  api.UpdateConfiguration.mockResolvedValue({ configuration: updated });
  await user.click(
    within(document.getElementById('rules-form')!).getByRole('button', { name: 'Save changes' }),
  );
  await waitFor(() =>
    expect(api.UpdateConfiguration).toHaveBeenCalledWith({ revision: 'reviewed', min_width: 2048 }),
  );
  expect(api.Action).not.toHaveBeenCalled();
});

test.each(['same page', 'another page'])(
  'a late global settings reload preserves focus moved to %s',
  async (destination) => {
    const api = installBridge(),
      user = userEvent.setup();
    api.Configuration.mockResolvedValue({ error: 'Saved document could not be read.' });
    render(
      <ClientProvider>
        <ImageSettingsProvider>
          <App />
        </ImageSettingsProvider>
      </ClientProvider>,
    );
    const recovery = await screen.findByRole('button', { name: 'Reload settings' });
    await waitFor(() => expect(recovery).toBeEnabled());
    let finish!: (value: { configuration: typeof configuration }) => void;
    api.Configuration.mockResolvedValue({ configuration: structuredClone(configuration) });
    api.Configuration.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          finish = resolve;
        }),
    );
    recovery.focus();
    await user.keyboard('{Enter}');
    const target = screen.getByRole('button', { name: 'Settings' });
    if (destination === 'another page') await user.click(target);
    else target.focus();
    const expected = document.activeElement;
    await act(async () => finish({ configuration: structuredClone(configuration) }));
    await waitFor(() => expect(screen.queryByRole('alert')).not.toBeInTheDocument());
    await new Promise((resolve) => requestAnimationFrame(resolve));
    expect(expected).toHaveFocus();
    expect(api.UpdateConfiguration).not.toHaveBeenCalled();
    expect(api.Action).not.toHaveBeenCalled();
  },
);

test('keyboard reconnect keeps its retry focus on failure and reaches the page heading after recovery', async () => {
  const api = installBridge(),
    user = userEvent.setup();
  api.Status.mockResolvedValue({ connected: false, code: 'service_unavailable' });
  render(
    <ClientProvider>
      <ImageSettingsProvider>
        <App />
      </ImageSettingsProvider>
    </ClientProvider>,
  );
  const reconnect = await screen.findByRole('button', { name: 'Reconnect' });
  await waitFor(() => expect(reconnect).toBeEnabled());
  const settings = screen.getByRole('button', { name: 'Settings' });
  expect(settings).toHaveTextContent('Settings');
  screen.getByRole('button', { name: 'History' }).focus();
  await user.tab();
  expect(reconnect).toHaveFocus();
  await user.tab();
  expect(settings).toHaveFocus();
  await user.tab({ shift: true });
  expect(reconnect).toHaveFocus();
  await user.keyboard('{Enter}');
  await waitFor(() => expect(reconnect).toBeEnabled());
  expect(reconnect).toHaveFocus();
  api.Status.mockResolvedValue(structuredClone(snapshot));
  await user.keyboard('{Enter}');
  await waitFor(() =>
    expect(screen.getByRole('heading', { name: 'Wallpaper', level: 1 })).toHaveFocus(),
  );
  expect(screen.queryByRole('button', { name: 'Reconnect' })).not.toBeInTheDocument();
  expect(api.Action).not.toHaveBeenCalled();
  expect(api.UpdateConfiguration).not.toHaveBeenCalled();
});

test('hidden settings do not poll and passive reads leave playback available', async () => {
  const api = installBridge(),
    user = userEvent.setup();
  let finish: (result: Awaited<ReturnType<typeof api.Capabilities>>) => void = () => {};
  const running = structuredClone(snapshot);
  running.status!.paused = false;
  api.Status.mockResolvedValue(running);
  api.Capabilities.mockImplementation(
    () =>
      new Promise((resolve) => {
        finish = resolve;
      }),
  );
  render(
    <ClientProvider>
      <ImageSettingsProvider>
        <App />
      </ImageSettingsProvider>
    </ClientProvider>,
  );
  await waitFor(() => expect(screen.getByRole('button', { name: 'Next wallpaper' })).toBeEnabled());
  expect(api.ServiceState).not.toHaveBeenCalled();
  expect(api.CacheStatus).not.toHaveBeenCalled();
  expect(api.Capabilities).not.toHaveBeenCalled();
  await user.click(screen.getByRole('button', { name: 'Settings' }));
  await waitFor(() => expect(api.Capabilities).toHaveBeenCalledTimes(1));
  await waitFor(() => expect(api.ServiceState).toHaveBeenCalled());
  expect(api.CacheStatus).not.toHaveBeenCalled();
  await user.click(screen.getByText('Storage usage'));
  await waitFor(() => expect(api.CacheStatus).toHaveBeenCalled());
  await user.click(screen.getByRole('button', { name: 'Now' }));
  expect(screen.getByRole('button', { name: 'Next wallpaper' })).toBeEnabled();
  expect(screen.getByRole('button', { name: 'Pause rotation' })).toBeEnabled();
  await act(async () => finish({}));
});

test.each(['Now', 'History'])(
  '%s recovery opens and focuses the affected controls',
  async (origin) => {
    const api = installBridge(),
      user = userEvent.setup();
    const config = structuredClone(configuration);
    const current = {
      ...snapshot.current!,
      source_id: config.folders[0].id,
      availability: 'unavailable',
      reason: 'backend_ambiguous',
    };
    const state = {
      ...snapshot,
      status: {
        ...snapshot.status,
        last_error: { code: 'backend_ambiguous', message: 'Choose a backend' },
      },
      current,
    };
    api.Status.mockImplementation(async () => structuredClone(state));
    api.Configuration.mockImplementation(async () => ({ configuration: structuredClone(config) }));
    api.History.mockImplementation(async () => ({ page: { entries: [structuredClone(current)] } }));
    render(
      <ClientProvider>
        <ImageSettingsProvider>
          <App />
        </ImageSettingsProvider>
      </ClientProvider>,
    );
    const review = async () => {
      await user.click(screen.getByRole('button', { name: origin }));
      const button = await screen.findByRole('button', {
        name: /^Review (desktop settings|image settings|image filters)/,
      });
      button.focus();
      await user.keyboard('{Enter}');
    };
    await review();
    await waitFor(() =>
      expect(document.querySelector('#desktop-options[open] summary')).toHaveFocus(),
    );
    current.reason = 'filter_mismatch';
    state.status.last_error = { code: 'rule_unavailable', message: 'Review rules' };
    await act(async () => {
      document.dispatchEvent(new Event('visibilitychange'));
    });
    await review();
    await waitFor(() =>
      expect(document.querySelector('#image-filters[open] summary')).toHaveFocus(),
    );
    config.revision = 'updated';
    config.folders[0].image_rules = { ...config.rules };
    await act(async () => {
      document.dispatchEvent(new Event('visibilitychange'));
    });
    await user.click(screen.getByRole('button', { name: 'Sources' }));
    await user.click(await screen.findByRole('button', { name: 'Reload settings' }));
    await review();
    await waitFor(() =>
      expect(
        document.querySelector('#folder-options[open] #folder-filter-rule-mode'),
      ).toHaveFocus(),
    );
  },
);

test('defers Sources until visited and retains edits across navigation', async () => {
  const api = installBridge(),
    user = userEvent.setup();
  api.Configuration.mockResolvedValue({
    configuration: {
      ...configuration,
      folders: Array.from({ length: 40 }, (_, i) => ({
        ...configuration.folders[0],
        id: String(i),
        name: 'folder' + i,
      })),
    },
  });
  render(
    <ClientProvider>
      <ImageSettingsProvider>
        <App />
      </ImageSettingsProvider>
    </ClientProvider>,
  );
  await screen.findByLabelText('Image actions');
  expect(document.querySelectorAll('#page-providers *')).toHaveLength(0);
  await user.click(screen.getByRole('button', { name: 'Sources' }));
  await user.click(screen.getByRole('button', { name: 'Add source options' }));
  await user.click(screen.getByRole('button', { name: 'Wallhaven search' }));
  const draft = await screen.findByRole('textbox', { name: 'Search terms (optional)' });
  await user.type(draft, 'sky');
  await user.click(screen.getByRole('button', { name: 'Now' }));
  await user.click(screen.getByRole('button', { name: 'Sources' }));
  expect(draft).toBeVisible();
  expect(draft).toHaveValue('sky');
});

test('a slow History read does not block Next after returning to Now', async () => {
  const api = installBridge(),
    user = userEvent.setup();
  let resolveHistory = () => {};
  api.History.mockImplementationOnce(
    () =>
      new Promise((resolve) => {
        resolveHistory = () => resolve({ page: { entries: [] } });
      }),
  );
  render(
    <ClientProvider>
      <ImageSettingsProvider>
        <App />
      </ImageSettingsProvider>
    </ClientProvider>,
  );
  await screen.findByLabelText('Image actions');
  await user.click(screen.getByRole('button', { name: 'History' }));
  await waitFor(() => expect(api.History).toHaveBeenCalledTimes(1));
  await user.click(screen.getByRole('button', { name: 'Now' }));
  const next = screen.getByRole('button', { name: 'Next wallpaper' });
  expect(next).toBeEnabled();
  await user.click(next);
  expect(api.Action).toHaveBeenCalledWith('next');
  await act(async () => resolveHistory());
  expect(screen.getByRole('heading', { name: 'Wallpaper' })).toBeVisible();
});

test.each(['first selection', 'disabled origin', 'mixed sources'])(
  'Now routes a failed %s using enabled sources',
  async (scenario) => {
    const api = installBridge(),
      user = userEvent.setup();
    const config = structuredClone(configuration),
      state = structuredClone(snapshot);
    state.status!.last_error = { code: 'selection_failed', message: 'No matching image' };
    const folder = config.folders[0];
    if (scenario === 'disabled origin') {
      state.current!.source_id = folder.id;
      folder.enabled = false;
      folder.input_enabled = false;
      folder.image_rules = { ...config.rules };
    } else {
      delete state.current;
      delete state.status!.current;
      state.status!.history_length = 0;
    }
    if (scenario !== 'first selection')
      config.folders.push({
        ...folder,
        id: 'second',
        name: 'Second',
        enabled: true,
        input_enabled: true,
        path: '/Pictures/Second',
        image_rules: { ...config.rules, min_width: 3840 },
      });
    api.Status.mockResolvedValue(state);
    api.Configuration.mockResolvedValue({ configuration: config });
    render(
      <ClientProvider>
        <ImageSettingsProvider>
          <App />
        </ImageSettingsProvider>
      </ClientProvider>,
    );
    const button = await screen.findByRole('button', {
      name: scenario === 'mixed sources' ? 'Review sources' : 'Review image filters',
    });
    button.focus();
    await user.keyboard('{Enter}');
    if (scenario === 'first selection') {
      await waitFor(() =>
        expect(document.querySelector('#image-filters[open] summary')).toHaveFocus(),
      );
    } else if (scenario === 'disabled origin') {
      await waitFor(() =>
        expect(
          document.querySelector('#folder-options[open] #folder-filter-rule-mode'),
        ).toHaveFocus(),
      );
      expect(screen.getByRole('spinbutton', { name: 'Minimum width (pixels)' })).toHaveValue(3840);
    } else {
      await waitFor(() => expect(document.getElementById('providers-title')).toHaveFocus());
    }
    expect(api.Action).not.toHaveBeenCalled();
  },
);

test('announces a replay error once while refreshing and keeps the recovery message locally', async () => {
  const api = installBridge();
  const user = userEvent.setup();
  const error = 'The wallpaper could not be applied. Check the desktop.';
  let resume!: () => void;
  api.ReplayHistory.mockImplementation(async () => {
    api.Status.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          resume = () => resolve(structuredClone(snapshot));
        }),
    );
    return { ...structuredClone(snapshot), code: 'desktop_failed', error };
  });
  render(
    <ClientProvider>
      <ImageSettingsProvider>
        <App />
      </ImageSettingsProvider>
    </ClientProvider>,
  );
  await waitFor(() => expect(screen.getByRole('button', { name: 'Next wallpaper' })).toBeEnabled());
  await user.click(screen.getByRole('button', { name: 'History' }));
  const replay = await screen.findByRole('button', { name: 'Display again: coast.jpg' });
  await user.click(replay);
  expect(await screen.findByRole('alert')).toHaveTextContent(error);
  expect(screen.getAllByText(error)).toHaveLength(1);
  await act(() => resume());
  await waitFor(() => expect(replay).toHaveFocus());
  const retained = screen.getByText(error);
  expect(retained).toBeVisible();
  expect(retained.closest('[role="status"],[role="alert"],[aria-live]')).toBeNull();
  expect(api.ReplayHistory).toHaveBeenCalledOnce();
});
