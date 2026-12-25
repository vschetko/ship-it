// A stand-in for the browser WebSocket, for spec 0005 items 35 and 37. Like the browser's, it
// reports a failed handshake as error then close 1006, and close() as a later close event.
export class FakeWebSocket extends EventTarget {
  static readonly CONNECTING = 0;
  static readonly OPEN = 1;
  static readonly CLOSING = 2;
  static readonly CLOSED = 3;
  static instances: FakeWebSocket[] = [];

  readonly CONNECTING = 0;
  readonly OPEN = 1;
  readonly CLOSING = 2;
  readonly CLOSED = 3;

  readyState = 0;
  readonly url: string;
  sent: string[] = [];
  closedByClient = false;

  onopen: ((e: Event) => void) | null = null;
  onmessage: ((e: MessageEvent) => void) | null = null;
  onerror: ((e: Event) => void) | null = null;
  onclose: ((e: CloseEvent) => void) | null = null;

  constructor(url: string | URL) {
    super();
    this.url = String(url);
    FakeWebSocket.instances.push(this);
  }

  static reset() {
    FakeWebSocket.instances = [];
  }

  static get last(): FakeWebSocket {
    const s = FakeWebSocket.instances.at(-1);
    if (!s) throw new Error('no WebSocket was opened');
    return s;
  }

  send(data: string) {
    this.sent.push(data);
  }

  close(code = 1005) {
    if (this.readyState >= 2) return;
    this.closedByClient = true;
    this.readyState = 2;
    queueMicrotask(() => this.serverCloses(code));
  }

  serverOpens() {
    this.readyState = 1;
    const e = new Event('open');
    this.onopen?.(e);
    this.dispatchEvent(e);
  }

  serverSends(message: unknown) {
    const e = new MessageEvent('message', { data: JSON.stringify(message) });
    this.onmessage?.(e);
    this.dispatchEvent(e);
  }

  serverCloses(code: number, reason = '') {
    this.readyState = 3;
    if (code === 1006) {
      const error = new Event('error');
      this.onerror?.(error);
      this.dispatchEvent(error);
    }
    const e = new CloseEvent('close', { code, reason });
    this.onclose?.(e);
    this.dispatchEvent(e);
  }
}
