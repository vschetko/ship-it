// The live event source (spec 0005 item 35): the run socket, with resume.
import {
  CloseGone,
  CloseReasonGonePrefix,
  CloseReasonServerUpdated,
  CloseReplaced,
  type CommandPayload,
} from '../protocol/generated';
import type { ServerMessage } from '../protocol/messages';
import type { RunSource, SourceStatus } from './source';

/** Delays between reconnect attempts; the last one repeats. */
export const backoffMs = [250, 500, 1000, 2000, 4000];
/** How long after a drop the source keeps trying before it reports gone. */
export const resumeWindowMs = 30_000;
/**
 * How long a connected socket may stay silent before it counts as dropped. The server sends
 * a tick every 100 ms, so 3 s of silence means a dead link the browser hasn't noticed (D51).
 */
export const silenceMs = 3_000;

export interface LiveSourceOptions {
  runId: string;
  /** The socket's URL without its query; defaults to /ws on this origin. */
  url?: string;
  WebSocketImpl?: typeof WebSocket;
}

/**
 * The absolute ws: or wss: URL of /ws on this origin. Relative WebSocket URLs throw in
 * browsers older than 2024, which Vite's default build target still includes.
 */
export function defaultSocketUrl(loc: Pick<Location, 'protocol' | 'host'> = location): string {
  return `${loc.protocol === 'https:' ? 'wss:' : 'ws:'}//${loc.host}/ws`;
}

export function liveSource({
  runId,
  url = defaultSocketUrl(),
  WebSocketImpl = WebSocket,
}: LiveSourceOptions): RunSource {
  let socket: WebSocket | null = null;
  let lastSeq = 0;
  // The server process that holds the run, from run_started (D53).
  let instance: string | null = null;
  let attempt = 0;
  let droppedAt: number | null = null;
  let timer: ReturnType<typeof setTimeout> | null = null;
  // Ends the resume window even if a reconnect hangs in CONNECTING and never closes.
  let deadline: ReturnType<typeof setTimeout> | null = null;
  let watchdog: ReturnType<typeof setTimeout> | null = null;
  let closed = false;
  let onMessage: (message: ServerMessage) => void = () => {};
  let onStatus: (status: SourceStatus) => void = () => {};

  const clearDeadline = () => {
    if (deadline !== null) clearTimeout(deadline);
    deadline = null;
  };

  const clearWatchdog = () => {
    if (watchdog !== null) clearTimeout(watchdog);
    watchdog = null;
  };

  const stop = (status?: SourceStatus) => {
    closed = true;
    if (timer !== null) clearTimeout(timer);
    timer = null;
    clearDeadline();
    clearWatchdog();
    if (status) onStatus(status);
  };

  // The connection is gone: resume from the last seq, within the resume window.
  const drop = () => {
    clearWatchdog();
    const now = Date.now();
    if (droppedAt === null) {
      droppedAt = now;
      deadline = setTimeout(() => {
        const pending = socket;
        socket = null;
        stop('gone');
        pending?.close();
      }, resumeWindowMs);
    }
    const delay = backoffMs[Math.min(attempt, backoffMs.length - 1)] ?? 4000;
    if (now + delay - droppedAt > resumeWindowMs) return stop('gone');
    attempt++;
    onStatus('reconnecting');
    timer = setTimeout(connect, delay);
  };

  // Restarted on open and on every message; on expiry the silent socket is dropped.
  const watch = (ws: WebSocket) => {
    clearWatchdog();
    watchdog = setTimeout(() => {
      if (closed || socket !== ws) return;
      socket = null; // its close event, when it comes, is ignored
      ws.close();
      drop();
    }, silenceMs);
  };

  const connect = () => {
    timer = null;
    const ws = new WebSocketImpl(`${url}?run=${encodeURIComponent(runId)}&after=${lastSeq}`);
    socket = ws;
    ws.onopen = () => {
      if (closed || socket !== ws) return;
      attempt = 0;
      droppedAt = null;
      clearDeadline();
      watch(ws);
      onStatus('connected');
    };
    ws.onmessage = (e: MessageEvent) => {
      if (closed || socket !== ws) return;
      watch(ws);
      const message = JSON.parse(String(e.data)) as ServerMessage;
      if (message.seq <= lastSeq) return; // already delivered before a reconnect
      lastSeq = message.seq;
      if (message.type === 'run_started') instance = message.payload.instance;
      onMessage(message);
    };
    ws.onclose = (e: CloseEvent) => {
      if (closed || socket !== ws) return;
      socket = null;
      clearWatchdog();
      if (e.code === 1000) return stop('ended');
      // A run doesn't outlive its server: a 4410 from another instance than run_started
      // named means a deploy replaced the server. kamal-proxy cuts sockets without a close
      // frame when a deploy drains, so this, not the 1001 below, is what players see (D53).
      if (
        e.code === CloseGone &&
        instance !== null &&
        e.reason.startsWith(CloseReasonGonePrefix) &&
        e.reason !== CloseReasonGonePrefix + instance
      ) {
        return stop('updated');
      }
      if (e.code === CloseReplaced || e.code === CloseGone) return stop('gone');
      // The server stopped for a deploy: the run died with it, so reconnecting would only
      // find 4410 (D52). Any other 1001 resumes like a drop.
      if (e.code === 1001 && e.reason === CloseReasonServerUpdated) return stop('updated');
      // Any other close, or a failed handshake (1006): resume from the last seq.
      drop();
    };
  };

  return {
    subscribe(message, status) {
      onMessage = message;
      onStatus = status;
      onStatus('connecting');
      connect();
      return () => this.close();
    },
    send(command: CommandPayload) {
      if (socket?.readyState !== WebSocketImpl.OPEN) return;
      socket.send(JSON.stringify({ type: 'command', payload: command }));
    },
    close() {
      if (closed) return;
      stop();
      socket?.close(1000);
      socket = null;
    },
  };
}
