// The event-source interface (spec 0005 item 35): live (WebSocket) and recorded sources
// deliver the same server messages, so one reducer renders both.
import type { CommandPayload } from '../protocol/generated';
import type { ServerMessage } from '../protocol/messages';

/**
 * idle: nothing attached. connecting: the first connection is opening. connected: messages
 * flow. reconnecting: the connection dropped, a retry is pending. ended: the run is over.
 * gone: the run can't be reached any more. updated: the server stopped for a deploy, and
 * the run went with it (ADR 0002).
 */
export type SourceStatus =
  'idle' | 'connecting' | 'connected' | 'reconnecting' | 'ended' | 'gone' | 'updated';

export interface RunSource {
  /** Starts delivering; returns a function that stops it. */
  subscribe(
    onMessage: (message: ServerMessage) => void,
    onStatus: (status: SourceStatus) => void,
  ): () => void;
  /** Sends a command; only a live source has it. A command sent while offline is lost. */
  send?: (command: CommandPayload) => void;
  close(): void;
}
