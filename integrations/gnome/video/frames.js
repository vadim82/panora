export function videoProfile(higherQuality) {
    return higherQuality ? {width: 1280, height: 720, fps: 30} : {width: 960, height: 540, fps: 20};
}

export function decoderCommand({width, height, fps}) {
    // FFmpeg autorotates before scaling. Express the source, the smallest
    // even frame and the profile limit as heights at the display aspect (dar).
    const sourceHeight = 'min(ih,iw/dar)';
    const minimumHeight = 'max(2,2/dar)';
    const maximumHeight = `min(${height},${width}/dar)`;
    const fittedHeight = `min(max(${sourceHeight},${minimumHeight}),${maximumHeight})`;
    const even = expression => `'max(2,2*round((${expression})/2))'`;
    const frameWidth = even(`${fittedHeight}*dar`);
    const frameHeight = even(fittedHeight);
    // Decode ahead of the renderer's presentation clock. Real-time input pacing
    // can stall the fps filter until a slideshow's next source frame.
    const filter = `fps=${fps},scale=${frameWidth}:${frameHeight}:reset_sar=1`;
    return ['/usr/bin/ffmpeg', '-nostdin', '-v', 'error', '-xerror',
        '-max_alloc', '33554432', '-protocol_whitelist', 'file', '-f', 'mov', '-enable_drefs', '0',
        '-threads', '2', '-stream_loop', '-1', '-i', '/proc/self/fd/3',
        '-map', '0:v:0', '-an', '-filter_threads', '1', '-vf', filter,
        '-threads', '1', '-c:v', 'ppm', '-pix_fmt', 'rgb24', '-f', 'image2pipe', 'pipe:1'];
}

// FFmpeg's P6 header gives the actual aspect-preserving size of each RGB frame.
export function readFrameHeader(bytes, profile) {
    const header = bytes?.subarray(0, 64) ?? [];
    const fields = /^P6\n(\d+) (\d+)\n255\n/.exec(String.fromCharCode(...header));
    if (!fields) {
        if (header.length === 64)
            throw new Error('Invalid decoder frame header');
        return null;
    }
    const width = Number(fields[1]);
    const height = Number(fields[2]);
    if (width < 1 || height < 1 || width > profile.width || height > profile.height)
        throw new Error('Decoder frame exceeds the video profile');
    const offset = fields[0].length;
    return {width, height, offset, end: offset + width * height * 3};
}

export function cropFrame(width, height, outputWidth, outputHeight) {
    const scale = Math.max(outputWidth / width, outputHeight / height);
    const scaledWidth = width * scale;
    const scaledHeight = height * scale;
    return {x: (outputWidth - scaledWidth) / 2, y: (outputHeight - scaledHeight) / 2,
        width: scaledWidth, height: scaledHeight};
}
