/** Body of GET /up (server/internal/httpapi/server.go). */
export interface Health {
  status: string;
  version: string;
  activeGames: number;
}

function isHealth(value: unknown): value is Health {
  if (typeof value !== 'object' || value === null) return false;
  const v = value as Record<string, unknown>;
  return (
    typeof v.status === 'string' &&
    typeof v.version === 'string' &&
    typeof v.activeGames === 'number'
  );
}

/** Fetches /up and narrows the response; throws on HTTP errors or an unexpected body. */
export async function fetchHealth(signal?: AbortSignal): Promise<Health> {
  const res = await fetch('/up', { signal });
  if (!res.ok) throw new Error(`GET /up: ${res.status}`);
  const body: unknown = await res.json();
  if (!isHealth(body)) throw new Error('GET /up: unexpected body');
  return body;
}
