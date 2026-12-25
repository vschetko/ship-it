// Spec 0005 item 35: the live event source.
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { CloseGone, CloseReasonGonePrefix, CloseReasonServerUpdated } from '../protocol/generated';
import type { ServerMessage } from '../protocol/messages';
import { defaultSocketUrl, liveSource } from './liveSource';
import type { SourceStatus } from './source';
import { FakeWebSocket } from './testdata/fakeWebSocket';
import { pipeline, runStarted, tick } from './testdata/messages';

const WS = FakeWebSocket as unknown as typeof WebSocket;

beforeEach(() => {
  vi.useFakeTimers();
  FakeWebSocket.reset();
});
afterEach(() => vi.useRealTimers());

function subscribe(url?: string) {
  const source = liveSource({ runId: 'abc', url, WebSocketImpl: WS });
  const messages: ServerMessage[] = [];
  const statuses: SourceStatus[] = [];
  source.subscribe(
    (m) => messages.push(m),
    (s) => statuses.push(s),
  );
  return { source, messages, statuses };
}

const sockets = () => FakeWebSocket.instances.length;
/** The default socket URL in jsdom (http://localhost:3000). */
const base = `ws://${location.host}/ws`;
const wait = (ms: number) => vi.advanceTimersByTimeAsync(ms);

describe('liveSource (item 35)', () => {
  it('connects from seq 0, reports connected and delivers messages', () => {
    const { messages, statuses } = subscribe();
    expect(FakeWebSocket.last.url).toBe(`${base}?run=abc&after=0`);
    FakeWebSocket.last.serverOpens();
    FakeWebSocket.last.serverSends(runStarted());
    FakeWebSocket.last.serverSends(tick(0));
    expect(statuses.at(-1)).toBe('connected');
    expect(messages).toEqual([runStarted(), tick(0)]);
  });

  it.each([
    ['http:', 'shipit.example', 'ws://shipit.example/ws'],
    ['https:', 'shipit.example', 'wss://shipit.example/ws'],
    ['http:', 'localhost:5173', 'ws://localhost:5173/ws'],
  ])('defaults to an absolute URL on this origin (%s //%s)', (protocol, host, want) => {
    // Relative WebSocket URLs throw in browsers older than 2024, which Vite's default
    // build target still includes (review of PR #29).
    expect(defaultSocketUrl({ protocol, host })).toBe(want);
  });

  it('uses the url it is given', () => {
    subscribe('ws://game.example/ws');
    expect(FakeWebSocket.last.url).toBe('ws://game.example/ws?run=abc&after=0');
  });

  it('reconnects after the last seq and drops messages it already delivered', async () => {
    const { messages, statuses } = subscribe();
    FakeWebSocket.last.serverOpens();
    FakeWebSocket.last.serverSends(runStarted());
    FakeWebSocket.last.serverSends(tick(0));
    FakeWebSocket.last.serverCloses(1006);
    expect(statuses.at(-1)).toBe('reconnecting');
    await wait(249);
    expect(sockets()).toBe(1);
    await wait(1);
    expect(sockets()).toBe(2);
    expect(FakeWebSocket.last.url).toBe(`${base}?run=abc&after=2`);
    FakeWebSocket.last.serverOpens();
    expect(statuses.at(-1)).toBe('connected');
    FakeWebSocket.last.serverSends(tick(0));
    FakeWebSocket.last.serverSends(tick(1));
    expect(messages.map((m) => m.seq)).toEqual([1, 2, 3]);
  });

  it('resumes after a 4001 (too slow)', async () => {
    const { statuses } = subscribe();
    FakeWebSocket.last.serverOpens();
    FakeWebSocket.last.serverSends(runStarted());
    FakeWebSocket.last.serverCloses(4001);
    expect(statuses.at(-1)).toBe('reconnecting');
    await wait(250);
    expect(FakeWebSocket.last.url).toBe(`${base}?run=abc&after=1`);
  });

  it('backs off 250, 500, 1000, 2000, then 4000 ms, and counts a failed handshake as a drop', async () => {
    const { statuses } = subscribe();
    for (const delay of [250, 500, 1000, 2000, 4000, 4000]) {
      const before = sockets();
      FakeWebSocket.last.serverCloses(1006);
      expect(statuses.at(-1)).toBe('reconnecting');
      await wait(delay - 1);
      expect(sockets()).toBe(before);
      await wait(1);
      expect(sockets()).toBe(before + 1);
    }
  });

  it('starts the backoff again after a successful reconnect', async () => {
    subscribe();
    FakeWebSocket.last.serverCloses(1006);
    await wait(250);
    FakeWebSocket.last.serverCloses(1006);
    await wait(500);
    FakeWebSocket.last.serverOpens();
    FakeWebSocket.last.serverCloses(1006);
    await wait(250);
    expect(sockets()).toBe(4);
  });

  it('reports gone once 30 s have passed since the drop', async () => {
    const { statuses } = subscribe();
    FakeWebSocket.last.serverOpens();
    FakeWebSocket.last.serverCloses(1006);
    let failed = sockets();
    for (let ms = 0; ms < 27_000; ms += 250) {
      await wait(250);
      if (sockets() > failed) {
        failed = sockets();
        FakeWebSocket.last.serverCloses(1006);
      }
    }
    expect(statuses).not.toContain('gone');
    for (let ms = 27_000; ms < 32_000; ms += 250) {
      await wait(250);
      if (sockets() > failed) {
        failed = sockets();
        FakeWebSocket.last.serverCloses(1006);
      }
    }
    expect(statuses.at(-1)).toBe('gone');
    await wait(60_000);
    expect(sockets()).toBe(failed);
  });

  it.each([
    [1000, 'ended'],
    [4002, 'gone'],
    [4410, 'gone'], // run gone (D30)
  ] as const)('close %i reports %s and does not reconnect', async (code, status) => {
    const { statuses } = subscribe();
    FakeWebSocket.last.serverOpens();
    FakeWebSocket.last.serverCloses(code);
    await wait(60_000);
    expect(statuses.at(-1)).toBe(status);
    expect(sockets()).toBe(1);
  });

  it('reports gone 30 s after a drop even if a reconnect never opens or closes', async () => {
    const { statuses } = subscribe();
    FakeWebSocket.last.serverOpens();
    FakeWebSocket.last.serverCloses(1006);
    await wait(250); // the reconnect attempt starts and then hangs in CONNECTING
    expect(sockets()).toBe(2);
    await wait(29_000);
    expect(statuses.at(-1)).toBe('reconnecting');
    await wait(1_000);
    expect(statuses.at(-1)).toBe('gone');
    expect(FakeWebSocket.last.closedByClient).toBe(true);
    await wait(60_000);
    expect(sockets()).toBe(2);
  });

  it('clears the deadline once a reconnect opens', async () => {
    const { statuses } = subscribe();
    FakeWebSocket.last.serverOpens();
    FakeWebSocket.last.serverCloses(1006);
    await wait(250);
    FakeWebSocket.last.serverOpens();
    // Messages keep flowing, so only the 30 s deadline could end this connection.
    for (let t = 0; t < 30; t++) {
      await wait(2_000);
      FakeWebSocket.last.serverSends(tick(t));
    }
    expect(sockets()).toBe(2);
    expect(statuses.at(-1)).toBe('connected');
  });

  it('reconnects when no message arrives for 3 s while connected (D51)', async () => {
    const { statuses } = subscribe();
    FakeWebSocket.last.serverOpens();
    FakeWebSocket.last.serverSends(runStarted());
    for (let t = 0; t < 10; t++) {
      await wait(2_000); // a message every 2 s keeps the link alive
      FakeWebSocket.last.serverSends(tick(t));
    }
    expect(sockets()).toBe(1);
    await wait(2_999);
    expect(sockets()).toBe(1);
    await wait(1);
    expect(FakeWebSocket.instances[0]?.closedByClient).toBe(true);
    expect(statuses.at(-1)).toBe('reconnecting');
    await wait(250);
    expect(sockets()).toBe(2);
    expect(FakeWebSocket.last.url).toBe(`${base}?run=abc&after=11`);
  });

  it('runs no watchdog before the socket opens', async () => {
    const { statuses } = subscribe();
    await wait(10_000);
    expect(sockets()).toBe(1);
    expect(statuses.at(-1)).toBe('connecting');
  });

  it('reports updated on 1001 "server updated" and does not reconnect (ADR 0002, D52)', async () => {
    const { statuses } = subscribe();
    FakeWebSocket.last.serverOpens();
    FakeWebSocket.last.serverCloses(1001, CloseReasonServerUpdated);
    await wait(60_000);
    expect(statuses.at(-1)).toBe('updated');
    expect(sockets()).toBe(1);
  });

  it('reports updated when a reconnect finds another server instance (kamal-proxy, D53)', async () => {
    const { statuses } = subscribe();
    FakeWebSocket.last.serverOpens();
    FakeWebSocket.last.serverSends(runStarted(pipeline, 'inst-a'));
    // kamal-proxy cuts the socket without a close frame when a deploy starts draining.
    FakeWebSocket.last.serverCloses(1006);
    await wait(250);
    FakeWebSocket.last.serverOpens();
    FakeWebSocket.last.serverCloses(CloseGone, CloseReasonGonePrefix + 'inst-b');
    expect(statuses.at(-1)).toBe('updated');
  });

  it('reports gone when the same server instance no longer has the run (D53)', async () => {
    const { statuses } = subscribe();
    FakeWebSocket.last.serverOpens();
    FakeWebSocket.last.serverSends(runStarted(pipeline, 'inst-a'));
    FakeWebSocket.last.serverCloses(1006);
    await wait(250);
    FakeWebSocket.last.serverOpens();
    FakeWebSocket.last.serverCloses(CloseGone, CloseReasonGonePrefix + 'inst-a');
    expect(statuses.at(-1)).toBe('gone');
  });

  it('reports gone on a 4410 before any run_started: no run to compare (D53)', () => {
    const { statuses } = subscribe();
    FakeWebSocket.last.serverOpens();
    FakeWebSocket.last.serverCloses(CloseGone, CloseReasonGonePrefix + 'inst-b');
    expect(statuses.at(-1)).toBe('gone');
  });

  it('reconnects on a 1001 with another reason: the server may still hold the run', async () => {
    const { statuses } = subscribe();
    FakeWebSocket.last.serverOpens();
    FakeWebSocket.last.serverCloses(1001, 'proxy restarting');
    expect(statuses.at(-1)).toBe('reconnecting');
    await wait(250);
    expect(sockets()).toBe(2);
  });

  it('sends a command', () => {
    const { source } = subscribe();
    FakeWebSocket.last.serverOpens();
    source.send?.({ kind: 'retry', job: { commit: 3, block: 'unit' } });
    expect(FakeWebSocket.last.sent.map((s) => JSON.parse(s) as unknown)).toEqual([
      { type: 'command', payload: { kind: 'retry', job: { commit: 3, block: 'unit' } } },
    ]);
  });

  it('close() closes the socket and does not reconnect', async () => {
    const { source } = subscribe();
    FakeWebSocket.last.serverOpens();
    source.close();
    await wait(60_000);
    expect(FakeWebSocket.last.closedByClient).toBe(true);
    expect(sockets()).toBe(1);
  });
});
