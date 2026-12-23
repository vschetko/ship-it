import type { EchoPayload, Envelope } from './generated';

/*
 * tygo generates the envelope and payloads, but MessageType comes out as plain `string`,
 * so TypeScript can't narrow on `type` (day-1 check, docs/decisions-log.md). Each message
 * gets one line here, with its literal type: add one per new protocol.MessageType constant.
 */
type Message<TType extends string, TPayload> = Omit<Envelope<TPayload>, 'type'> & {
  type: TType;
};

export type EchoMessage = Message<'echo', EchoPayload>;

/** Every message the server sends. Narrow with `switch (msg.type)`. */
export type ServerMessage = EchoMessage;
