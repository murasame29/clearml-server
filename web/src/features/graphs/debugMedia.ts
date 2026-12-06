export type DebugSampleRef = { task: string; metric: string; variant: string; iter: number; url: string; timestamp?: number; key?: string };

const AUDIO = /\.(wav|mp3|ogg|flac|m4a|aac)(\?|$)/i;
const VIDEO = /\.(mp4|webm|mov|avi|mkv)(\?|$)/i;
const HTML = /\.(html?|txt|json|log|csv|md)(\?|$)/i;

export type MediaKind = 'image' | 'player' | 'html';

/** Image, video, audio or HTML, from a debug sample URL. */
export function mediaKind(url: string): MediaKind {
  if (VIDEO.test(url) || AUDIO.test(url)) return 'player';
  if (HTML.test(url)) return 'html';
  return 'image';
}

/** True for video and audio samples. */
export const isVideoOrAudio = (url: string) => VIDEO.test(url) || AUDIO.test(url);

/** True for URLs served by the ClearML file server. */
export function isFileserverUrl(url: string): boolean {
  try {
    const parsed = new URL(url, window.location.origin);
    return parsed.port === '8081' || parsed.pathname.startsWith('/files/');
  } catch {
    return false;
  }
}

/** File name part of a URL. */
export const fileName = (url: string) => decodeURIComponent(url.split('?')[0].split('/').at(-1) ?? url);
