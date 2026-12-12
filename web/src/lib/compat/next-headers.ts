export async function headers() {
  return {
    get: (name: string) => {
      if (name.toLowerCase() === 'user-agent') {
        return typeof navigator !== 'undefined' ? navigator.userAgent : '';
      }
      return null;
    },
  };
}

export async function cookies() {
  return {
    get: (name: string) => {
      if (typeof document === 'undefined') return undefined;
      const match = document.cookie.match(new RegExp('(^|;\\s*)(' + name + ')=([^;]*)'));
      return match ? { value: decodeURIComponent(match[3]) } : undefined;
    },
    set: (name: string, value: string, opts?: any) => {
      if (typeof document === 'undefined') return;
      document.cookie = `${name}=${encodeURIComponent(value)};path=/;max-age=${opts?.maxAge || 86400}`;
    },
    delete: (name: string) => {
      if (typeof document === 'undefined') return;
      document.cookie = `${name}=;path=/;max-age=0`;
    },
  };
}
