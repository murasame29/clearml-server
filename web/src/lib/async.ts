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
