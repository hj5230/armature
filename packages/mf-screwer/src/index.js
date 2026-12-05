const LOCAL_HOSTS = new Set(['localhost', '127.0.0.1', '[::1]', '::1']);

export function formatBytes(bytes, decimals = 1) {
  if (!Number.isFinite(bytes) || bytes <= 0) return '0 B';
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  const i = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1);
  return `${(bytes / 1024 ** i).toFixed(i === 0 ? 0 : decimals)} ${units[i]}`;
}

export function formatDuration(ms) {
  if (!Number.isFinite(ms) || ms < 0) return '0ms';
  if (ms < 1000) return `${Math.round(ms * 10) / 10}ms`;
  return `${(ms / 1000).toFixed(2)}s`;
}

/**
 * Rewrites localhost-baked MF remote URLs to the serving LAN hostname while
 * leaving explicit remote origins (e.g. https://sky.example.com/mf-screwer)
 * and relative paths completely untouched.
 */
export function rewriteRemoteEntry(entry, currentHostname) {
  if (!currentHostname || LOCAL_HOSTS.has(currentHostname)) return entry;
  try {
    const url = new URL(entry);
    if (!LOCAL_HOSTS.has(url.hostname)) return entry;
    url.hostname = currentHostname;
    return url.toString();
  } catch {
    return entry;
  }
}

export function createRemoteOriginPlugin() {
  return {
    name: 'armature-remote-origin',
    beforeInit(args) {
      const hostname = globalThis.location?.hostname;
      if (!hostname || LOCAL_HOSTS.has(hostname)) return args;
      for (const remotes of [args.userOptions?.remotes, args.options?.remotes]) {
        for (const r of remotes ?? []) {
          if (typeof r.entry === 'string') {
            r.entry = rewriteRemoteEntry(r.entry, hostname);
          }
        }
      }
      return args;
    },
  };
}
