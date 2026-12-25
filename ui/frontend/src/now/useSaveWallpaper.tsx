import { useState, type MouseEvent } from 'react';
import { usePanora } from '../client';
import { Button, Notice } from '../components/ui';

interface Feedback {
  message: string;
  error?: boolean;
  chooseFolder?: boolean;
}

export function useSaveWallpaper(disabled: boolean) {
  const ui = usePanora();
  const config = ui.liveConfiguration || ui.configuration;
  const { instance_id: instance, current } = ui.snapshot?.status || {};
  const [pending, setPending] = useState(false);
  const [resultFeedback, publish] = useState<{
    instance: string;
    history: string;
    feedback: Feedback;
  }>();
  const feedback =
    resultFeedback && resultFeedback.instance === instance && resultFeedback.history === current?.id
      ? resultFeedback.feedback
      : undefined;
  if (config?.save_folder === undefined || !current || !instance) return {};

  async function save(event: MouseEvent<HTMLButtonElement>, pick: boolean) {
    if (!config || !instance || !current || pending) return;
    const revision = config.revision;
    const setFeedback = (feedback: Feedback) => {
      const status = ui.getState().snapshot?.status;
      if (status?.instance_id !== instance || status.current?.id !== current.id) {
        publish(undefined);
        return;
      }
      publish({ instance, history: current.id, feedback });
    };
    const menu = event.currentTarget.closest('details');
    if (menu) {
      menu.querySelector('summary')?.focus();
      menu.open = false;
    }
    setPending(true);
    try {
      let folder: string | undefined;
      if (pick) {
        const chosen = await ui.request('PickSaveFolder');
        if (chosen.canceled) return;
        if (!chosen.path) {
          setFeedback({
            message: chosen.error || 'The save folder could not be opened.',
            error: true,
          });
          return;
        }
        folder = chosen.path;
      }
      setFeedback({ message: 'Saving wallpaper…' });
      const result = await ui.request(
        'SaveWallpaper',
        [{ instance, history: current.id, image_id: current.image_id, revision, folder }],
        { settings: false },
      );
      if (!result.saved) {
        setFeedback({
          message: result.error || 'The wallpaper could not be saved.',
          error: true,
          chooseFolder: result.code === 'save_folder',
        });
        if (
          result.code === 'current_changed' ||
          result.code === 'instance_changed' ||
          result.code === 'config_conflict'
        )
          await ui.refresh();
        return;
      }
      let message = result.already_saved
        ? 'Already saved'
        : `Saved to ${result.folder_name || 'the chosen folder'}`;
      if (folder) {
        const settings = await ui.request(
          'UpdateConfiguration',
          [{ revision, save_folder: folder }],
          {
            mutation: true,
            shouldSend: () => ui.getState().snapshot?.status?.instance_id === instance,
          },
        );
        if (!settings.configuration) message += '. The folder preference could not be confirmed.';
      }
      setFeedback({ message });
    } finally {
      setPending(false);
    }
  }

  return {
    actions: (
      <>
        <Button
          disabled={disabled}
          pending={pending}
          onClick={(event) => void save(event, !config.save_folder)}
        >
          Save
        </Button>
        {feedback?.chooseFolder && (
          <Button disabled={disabled} pending={pending} onClick={(event) => void save(event, true)}>
            Choose another folder
          </Button>
        )}
      </>
    ),
    notice: (
      <div>
        <Notice
          aria-live={feedback?.error ? undefined : 'polite'}
          tone={feedback?.error ? 'error' : pending ? 'info' : 'success'}
        >
          {feedback?.message}
        </Notice>
      </div>
    ),
  };
}
