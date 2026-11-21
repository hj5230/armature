export type BaseMap = Record<string, unknown>;

export type ToMessage<M extends BaseMap> = {
  [K in keyof M & string]: { type: K; payload: M[K] };
}[keyof M & string];

export interface FrameTransportOptions {
  /** Target origin passed to postMessage (defaults to '*'). */
  targetOrigin?: string;
  /** Optional allowlist of accepted incoming message origins. Empty allows any origin. */
  allowedOrigins?: string[];
  /** Custom window-like EventTarget for non-browser tests. */
  win?: Pick<Window, 'addEventListener' | 'removeEventListener' | 'parent'>;
}

export declare class IframeController<TOut extends BaseMap, TIn extends BaseMap> {
  constructor(iframe: HTMLIFrameElement, options?: FrameTransportOptions);
  send<K extends keyof TOut & string>(type: K, payload: TOut[K]): void;
  on<K extends keyof TIn & string>(type: K, cb: (payload: TIn[K]) => void): () => void;
  on(type: '*', cb: (msg: ToMessage<TIn>) => void): () => void;
  once<K extends keyof TIn & string>(type: K, cb: (payload: TIn[K]) => void): () => void;
  destroy(): void;
}

export declare class IframeGuest<TOut extends BaseMap, TIn extends BaseMap> {
  constructor(options?: FrameTransportOptions);
  send<K extends keyof TOut & string>(type: K, payload: TOut[K]): void;
  on<K extends keyof TIn & string>(type: K, cb: (payload: TIn[K]) => void): () => void;
  on(type: '*', cb: (msg: ToMessage<TIn>) => void): () => void;
  once<K extends keyof TIn & string>(type: K, cb: (payload: TIn[K]) => void): () => void;
  destroy(): void;
}
