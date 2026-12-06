/** Tells whether an event target lies inside an element. */
export function containsTarget(element: Element | null | undefined, target: EventTarget | null): boolean {
  return target instanceof Node && Boolean(element?.contains(target));
}

/** Returns the event target as an Element, or null for text nodes and non-DOM targets. */
export function targetElement(target: EventTarget | null): Element | null {
  return target instanceof Element ? target : null;
}
