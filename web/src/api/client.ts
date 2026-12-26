// The REST client (spec 0005 items 5, 38): typed from api/openapi.yaml through
// openapi-typescript, called through openapi-fetch.
import createClient from 'openapi-fetch';
import type { components, paths } from './generated';

export type Level = components['schemas']['Level'];
export type Pipeline = components['schemas']['Pipeline'];
export type Run = components['schemas']['Run'];
export type Problem = components['schemas']['Problem'];
export type Validation = components['schemas']['Validation'];
export type PipelineError = components['schemas']['PipelineError'];

/** An API error, built from the RFC 9457 problem the server answered with. */
export class ApiError extends Error {
  readonly status: number;
  readonly field?: string;
  readonly detail?: string;
  /** The rules a refused pipeline breaks (422 from POST /api/runs). */
  readonly errors?: PipelineError[];

  constructor(status: number, problem?: Partial<Problem>) {
    super(problem?.detail ?? problem?.title ?? `HTTP ${status}`);
    this.name = 'ApiError';
    this.status = status;
    this.field = problem?.field;
    this.detail = problem?.detail;
    this.errors = problem?.errors;
  }
}

// A fresh client per call reads globalThis.fetch when it is called, so tests can stub it.
// The base URL is absolute because Request needs one; in the browser it is this origin.
function client() {
  return createClient<paths>({
    baseUrl: location.origin,
    fetch: (request) => globalThis.fetch(request),
  });
}

function fail(response: Response, error: unknown): never {
  throw new ApiError(response.status, (error ?? undefined) as Partial<Problem> | undefined);
}

/** GET /api/levels: every level's public fields, in id order. */
export async function listLevels(): Promise<Level[]> {
  const { data, error, response } = await client().GET('/api/levels');
  if (!data) fail(response, error);
  return data;
}

/** POST /api/levels/{id}/validate: what is wrong with a pipeline, if anything. */
export async function validatePipeline(
  level: string,
  pipeline: Pipeline,
  signal: AbortSignal,
): Promise<Validation> {
  const { data, error, response } = await client().POST('/api/levels/{id}/validate', {
    params: { path: { id: level } },
    body: pipeline,
    signal,
  });
  if (!data) fail(response, error);
  return data;
}

/** POST /api/runs: starts a waiting run; attach to it at /ws?run=<id> before attachBy. */
export async function startRun(level: string, pipeline: Pipeline): Promise<Run> {
  const { data, error, response } = await client().POST('/api/runs', {
    body: { level, pipeline },
  });
  if (!data) fail(response, error);
  return data;
}
