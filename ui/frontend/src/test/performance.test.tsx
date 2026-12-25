import { act, render } from '@testing-library/react';
import { Profiler } from 'react';
import { expect, test, vi } from 'vitest';
import { App } from '../App';
import { ClientProvider } from '../client';
import { ImageSettingsProvider } from '../settings/ImageSettings';
import { configuration, installBridge, snapshot } from './fixtures';

test('40 folders mount on Now and identical polls cause no additional commits', async () => {
  const api = installBridge();
  api.Status.mockImplementation(async () =>
    structuredClone({
      ...snapshot,
      status: { ...snapshot.status!, configuration_revision: configuration.revision },
    }),
  );
  const folders = Array.from({ length: 40 }, (_, i) => ({
    ...configuration.folders[0],
    id: 'folder-' + i,
    name: 'Folder ' + i,
    path: '/Pictures/' + i,
  }));
  api.Configuration.mockImplementation(async () => ({
    configuration: structuredClone({ ...configuration, folders }),
  }));
  const commits: number[] = [];
  vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] });
  try {
    await act(async () => {
      render(
        <Profiler id="app" onRender={(_, _phase, duration) => commits.push(duration)}>
          <ClientProvider>
            <ImageSettingsProvider>
              <App />
            </ImageSettingsProvider>
          </ClientProvider>
        </Profiler>,
      );
    });
    expect(document.getElementById('next')).toBeEnabled();
    const initial = commits.length;
    const polls = [];
    for (let i = 0; i < 5; i++) {
      const start = performance.now();
      await act(async () => {
        await vi.advanceTimersByTimeAsync(3000);
      });
      polls.push(performance.now() - start);
    }
    expect(api.Status).toHaveBeenCalledTimes(6);
    expect(api.Configuration).toHaveBeenCalledTimes(1);
    expect(commits).toHaveLength(initial);
    if (process.env.PANORA_BENCH) {
      console.log('PANORA_BENCH', JSON.stringify({ commits, polls }));
    }
  } finally {
    vi.useRealTimers();
  }
});
