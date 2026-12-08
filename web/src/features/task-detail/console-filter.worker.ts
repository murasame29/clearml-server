export type ConsoleFilterRequest = { pattern: string; messages: string[] };
export type ConsoleFilterResult = number[] | null;

self.addEventListener('message', ({ data }: MessageEvent<ConsoleFilterRequest>) => {
  try {
    const regex = new RegExp(data.pattern, 'i');
    const matches: number[] = [];
    data.messages.forEach((message, index) => {
      // eslint-disable-next-line no-restricted-syntax -- accumulate matches in one pass without copying on each match.
      if (regex.test(message)) matches.push(index);
    });
    self.postMessage(matches);
  } catch {
    self.postMessage(null);
  }
});
