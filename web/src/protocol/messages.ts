import type { Envelope, RunStartedPayload, TickPayload } from './generated';

/*
 * tygo generates the envelope and payloads, but MessageType comes out as plain `string`,
 * so TypeScript can't narrow on `type` (day-1 check, docs/decisions-log.md). Each message
 * gets one line here, with its literal type: add one per new protocol.MessageType constant.
 */
type Message<TType extends string, TPayload> = Omit<Envelope<TPayload>, 'type'> & {
  type: TType;
};

export type RunStartedMessage = Message<'run_started', RunStartedPayload>;
export type TickMessage = Message<'tick', TickPayload>;

/** Every message the server sends. Narrow with `switch (msg.type)`. */
export type ServerMessage = RunStartedMessage | TickMessage;
