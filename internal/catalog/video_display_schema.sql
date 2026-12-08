ALTER TABLE cached_content ADD COLUMN legacy_video_dimensions INTEGER NOT NULL DEFAULT 0
    CHECK (legacy_video_dimensions IN (0, 1));
UPDATE cached_content SET legacy_video_dimensions = 1 WHERE path GLOB '*.mp4';
ALTER TABLE cached_content ADD COLUMN subpixel_width INTEGER NOT NULL DEFAULT 0 CHECK (subpixel_width >= 0);
ALTER TABLE cached_content ADD COLUMN subpixel_height INTEGER NOT NULL DEFAULT 0 CHECK (subpixel_height >= 0);
ALTER TABLE cached_content ADD COLUMN subpixels_per_pixel INTEGER NOT NULL DEFAULT 0 CHECK (subpixels_per_pixel >= 0);
PRAGMA user_version = 7;
