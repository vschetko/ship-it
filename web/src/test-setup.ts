import '@testing-library/jest-dom/vitest';
import { cleanup } from '@testing-library/react';
import { afterEach } from 'vitest';

afterEach(cleanup);

// What React Flow needs from a browser and jsdom lacks (spec 0006). jsdom has no layout, so
// every element gets one fixed size: enough for nodes, handles and click-to-connect to work.
// Dragging needs real layout and is covered in the browser test (e2e/).
class ResizeObserverStub implements ResizeObserver {
  private readonly callback: ResizeObserverCallback;
  constructor(callback: ResizeObserverCallback) {
    this.callback = callback;
  }
  observe(target: Element) {
    // Asynchronous, as in a browser: React Flow ignores a size reported during its own setup.
    queueMicrotask(() => this.callback([{ target } as ResizeObserverEntry], this));
  }
  unobserve() {}
  disconnect() {}
}
globalThis.ResizeObserver = ResizeObserverStub;
globalThis.DOMMatrixReadOnly = class {
  m22 = 1;
} as unknown as typeof DOMMatrixReadOnly;
Object.defineProperties(HTMLElement.prototype, {
  offsetWidth: { configurable: true, get: () => 120 },
  offsetHeight: { configurable: true, get: () => 40 },
});
document.elementFromPoint = () => null;
