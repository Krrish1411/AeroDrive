/**
 * Converts SubRip (.srt) text into WebVTT format purely in RAM.
 */
export function srtToVtt(srtText: string): string {
  const normalized = srtText.replace(/\r\n/g, '\n').replace(/\r/g, '\n');
  const converted = normalized.replace(/(\d{2}:\d{2}:\d{2}),(\d{3})/g, '$1.$2');
  return `WEBVTT\n\n${converted.trim()}\n`;
}

export function createVttBlobUrl(srtText: string): string {
  const vtt = srtToVtt(srtText);
  return URL.createObjectURL(new Blob([vtt], { type: 'text/vtt' }));
}
