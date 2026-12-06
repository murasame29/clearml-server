/** Starts an async task from a synchronous callback; a failure goes to `onError` or is dropped. */
export function fireAndForget(task: () => Promise<unknown>, onError?: (error: unknown) => void): void {
  const run = async () => {
    try {
      await task();
    } catch (error) {
      onError?.(error);
    }
  };
  void run();
}

/** Awaits a promise and returns `fallback` if it rejects. */
export async function withFallback<T>(promise: Promise<T>, fallback: T): Promise<T> {
  try {
    return await promise;
  } catch {
    return fallback;
  }
}
