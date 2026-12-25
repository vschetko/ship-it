// Stubs globalThis.fetch, whether it is called with a URL or a Request.
import { vi } from 'vitest';

export const levels = ['sample-linear', 'sample-parallel'].map((name) => ({
  id: name,
  name,
  brief: `The ${name} brief.`,
  runMinutes: 60,
  runners: 2,
  availableBlocks: ['prod' as const],
  requiredBlocks: ['prod' as const],
  blocks: [{ kind: 'prod' as const, minutes: 1, runners: 1 }],
}));

function toRequest(input: RequestInfo | URL, init?: RequestInit): Request {
  return input instanceof Request ? input : new Request(new URL(input, location.origin), init);
}

export function stubFetch(respond: (path: string) => Response) {
  const fn = vi.fn((input: RequestInfo | URL, init?: RequestInit) =>
    Promise.resolve(respond(new URL(toRequest(input, init).clone().url).pathname)),
  );
  vi.stubGlobal('fetch', fn);
  return fn;
}

export function calls(fn: ReturnType<typeof stubFetch>) {
  return Promise.all(
    fn.mock.calls.map(async ([input, init]) => {
      const r = toRequest(input, init);
      return { method: r.method, path: new URL(r.url).pathname, body: await r.clone().text() };
    }),
  );
}
