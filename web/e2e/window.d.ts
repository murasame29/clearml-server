// Timing hooks the color-preference specs install in the page.
interface Window {
  __applyAt?: number;
  __savedAt?: number;
  __origFetch?: typeof fetch;
}
