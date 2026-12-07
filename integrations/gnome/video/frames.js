export function videoProfile(higherQuality) {
    return higherQuality ? {width: 1280, height: 720, fps: 30} : {width: 960, height: 540, fps: 20};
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
