// The live event source (spec 0005 item 35): the run socket, with resume.
import { CloseGone, CloseReplaced, type CommandPayload } from '../protocol/generated';
import type { ServerMessage } from '../protocol/messages';
import type { RunSource, SourceStatus } from './source';

/** Delays between reconnect attempts; the last one repeats. */
export const backoffMs = [250, 500, 1000, 2000, 4000];
/** How long after a drop the source keeps trying before it reports gone. */
export const resumeWindowMs = 30_000;

export interface LiveSourceOptions {
  runId: string;
  /** The socket's URL without its query; defaults to /ws on this origin. */
  url?: string;
  WebSocketImpl?: typeof WebSocket;
}

export function liveSource({
  runId,
  url = '/ws',
  WebSocketImpl = WebSocket,
}: LiveSourceOptions): RunSource {
  let socket: WebSocket | null = null;
  let lastSeq = 0;
  let attempt = 0;
  let droppedAt: number | null = null;
  let timer: ReturnType<typeof setTimeout> | null = null;
  let closed = false;
  let onMessage: (message: ServerMessage) => void = () => {};
  let onStatus: (status: SourceStatus) => void = () => {};

  const stop = (status?: SourceStatus) => {
    closed = true;
    if (timer !== null) clearTimeout(timer);
    timer = null;
    if (status) onStatus(status);
  };

  const connect = () => {
    timer = null;
    const ws = new WebSocketImpl(`${url}?run=${encodeURIComponent(runId)}&after=${lastSeq}`);
    socket = ws;
    ws.onopen = () => {
      if (closed || socket !== ws) return;
      attempt = 0;
      droppedAt = null;
      onStatus('connected');
    };
    ws.onmessage = (e: MessageEvent) => {
      if (closed || socket !== ws) return;
      const message = JSON.parse(String(e.data)) as ServerMessage;
      if (message.seq <= lastSeq) return; // already delivered before a reconnect
      lastSeq = message.seq;
      onMessage(message);
    };
    ws.onclose = (e: CloseEvent) => {
      if (closed || socket !== ws) return;
      socket = null;
      if (e.code === 1000) return stop('ended');
      if (e.code === CloseReplaced || e.code === CloseGone) return stop('gone');
      // Any other close, or a failed handshake (1006): resume from the last seq.
      const now = Date.now();
      droppedAt ??= now;
      const delay = backoffMs[Math.min(attempt, backoffMs.length - 1)] ?? 4000;
      if (now + delay - droppedAt > resumeWindowMs) return stop('gone');
      attempt++;
      onStatus('reconnecting');
      timer = setTimeout(connect, delay);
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
