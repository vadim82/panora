-- Supplemental metadata for validated video. Version 6 clients continue to
-- read and write coded dimensions in cached_content and ignore this table.
CREATE TABLE IF NOT EXISTS cached_video_display (
    hash TEXT PRIMARY KEY REFERENCES cached_content(hash) ON DELETE CASCADE,
    width INTEGER NOT NULL CHECK (width > 0),
    height INTEGER NOT NULL CHECK (height > 0),
    subpixel_width INTEGER NOT NULL,
    subpixel_height INTEGER NOT NULL,
    subpixels_per_pixel INTEGER NOT NULL,
    CHECK ((subpixels_per_pixel = 0 AND subpixel_width = 0 AND subpixel_height = 0) OR
           (subpixels_per_pixel > 0 AND subpixel_width > 0 AND subpixel_height > 0))
);
