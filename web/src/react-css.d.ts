import 'react';

// Lets style objects set CSS custom properties such as `--tag-color`.
declare module 'react' {
  interface CSSProperties {
    [property: `--${string}`]: string | number | undefined;
  }
}
