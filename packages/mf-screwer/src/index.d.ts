export declare function formatBytes(bytes: number, decimals?: number): string;
export declare function formatDuration(ms: number): string;
export declare function rewriteRemoteEntry(entry: string, currentHostname: string): string;
export declare function createRemoteOriginPlugin(): {
  name: string;
  beforeInit<T extends { userOptions?: { remotes?: Array<{ entry?: string }> }; options?: { remotes?: Array<{ entry?: string }> } }>(args: T): T;
};
