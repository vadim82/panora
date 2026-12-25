import { useLayoutEffect, useRef, useState } from 'react';
import { Button } from '../components/ui';
import type { ProviderMatchResult } from '../types';
import { SearchThumbnail } from './SearchThumbnail';

export function ProviderResults({
  count,
  unknown = 0,
  complete,
  samples,
  suggestion,
}: ProviderMatchResult & { count: number; suggestion: string }) {
  const [expanded, setExpanded] = useState(false);
  const toggle = useRef<HTMLButtonElement>(null);
  function revealToggle() {
    if (toggle.current === document.activeElement)
      toggle.current?.scrollIntoView({ block: 'nearest' });
  }
  useLayoutEffect(revealToggle, [expanded]);
  const previews = (samples ?? []).filter((sample) => sample.thumbnail).slice(0, 6);
  return (
    <>
      <div role="status">
        <strong>
          {count === 0 && (!complete || unknown > 0) ? (
            'No matches confirmed yet'
          ) : (
            <>
              {!complete && 'At least '}
              {count.toLocaleString()} {count === 1 ? 'wallpaper matches' : 'wallpapers match'} your
              filters
            </>
          )}
        </strong>
        {complete && count === 0 && unknown === 0 && <p>{suggestion}</p>}
        {unknown > 0 && (
          <p className="subtext">
            {unknown.toLocaleString()} more could not be checked because dimensions were
            unavailable.
          </p>
        )}
      </div>
      {previews.length > 0 && (
        <div className="search-sample-list provider-samples" onLoadCapture={revealToggle}>
          {previews.slice(0, expanded ? 6 : 3).map((sample, index) => (
            <div key={index}>
              <SearchThumbnail url={sample.thumbnail} alt={sample.title || 'Wallpaper preview'} />
              {sample.title && (
                <p className="sample-title" title={sample.title}>
                  {sample.title}
                </p>
              )}
              <p className="subtext">
                {sample.width} × {sample.height}
              </p>
            </div>
          ))}
        </div>
      )}
      {previews.length > 3 && (
        <Button ref={toggle} aria-expanded={expanded} onClick={() => setExpanded(!expanded)}>
          {expanded ? 'Show fewer previews' : 'Show more previews'}
        </Button>
      )}
    </>
  );
}
