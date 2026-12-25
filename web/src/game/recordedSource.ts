// The recorded event source (spec 0005 item 35): plays a list of server messages, one per
// tick, for the landing page replay (day 11) and for tests. It has no send.
import type { ServerMessage } from '../protocol/messages';
import type { RunSource } from './source';

export function recordedSource(
  messages: readonly ServerMessage[],
  { tickMs = 100 }: { tickMs?: number } = {},
): RunSource {
  let timer: ReturnType<typeof setInterval> | null = null;
  const stop = () => {
    if (timer !== null) clearInterval(timer);
    timer = null;
  };
  return {
    subscribe(onMessage, onStatus) {
      if (tickMs <= 0) {
        messages.forEach(onMessage);
        onStatus('ended');
        return stop;
      }
      onStatus('connected');
      let next = 0;
      const step = () => {
        const message = messages[next++];
        if (message) onMessage(message);
        if (next >= messages.length) {
          stop();
          onStatus('ended');
        }
      };
      step();
      if (next < messages.length) timer = setInterval(step, tickMs);
      return stop;
    },
    close: stop,
  };
}
