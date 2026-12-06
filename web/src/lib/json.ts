/** Parses JSON whose shape is fixed by the API or storage contract named by `T`. */
export function parseJson<T>(text: string): T {
  // eslint-disable-next-line @typescript-eslint/no-unsafe-return -- single JSON boundary: the shape is the server/storage contract.
  return JSON.parse(text);
}

/** Reads a fetch response body as JSON of the contract type `T`. */
export async function readJson<T>(response: Response): Promise<T> {
  return parseJson<T>(await response.text());
}

/** Narrows a value to a plain object so its fields can be read safely. */
export function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

/** Returns a readable message for a caught value. */
export function errorMessage(error: unknown): string {
  if (error instanceof Error) return error.message;
  if (typeof error === 'string') return error;
  return JSON.stringify(error) ?? '';
}

/** Reads a property by a computed name from an object whose type does not list it. */
export function fieldOf(value: object | null | undefined, key: string): unknown {
  return value && key in value ? Reflect.get(value, key) : undefined;
}

/** Returns `value` when it is one of `options`, otherwise `fallback`; narrows form input to a union type. */
export function optionOf<T extends string>(options: readonly T[], value: string, fallback: T): T {
  return options.find((option) => option === value) ?? fallback;
}
