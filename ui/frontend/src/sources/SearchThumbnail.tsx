import { useState } from 'react';

export function SearchThumbnail({ url, alt }: { url: string; alt: string }) {
  const [failed, setFailed] = useState(false);
  return url && !failed ? (
    <img src={url} alt={alt} onError={() => setFailed(true)} />
  ) : (
    <p className="subtext">Preview unavailable</p>
  );
}
