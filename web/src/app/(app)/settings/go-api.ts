// Go 迁移双路（settings 域共用）：配 NEXT_PUBLIC_BEACON_GO_API 时优先走 Go REST，
// 未配 / 网络失败 / 非 200（含 501 not_migrated 闸门）返回 null，调用方回退原 Server Action。
export async function goSettingsPost<T>(path: string, body: unknown): Promise<T | null> {
  const base = process.env.NEXT_PUBLIC_BEACON_GO_API;
  if (!base) return null;
  try {
    const res = await fetch(`${base.replace(/\/+$/, '')}${path}`, {
      method: 'POST', credentials: 'include', headers: { 'content-type': 'application/json' },
      body: JSON.stringify(body ?? {}),
    });
    if (!res.ok) return null;
    return (await res.json()) as T;
  } catch { return null; }
}
