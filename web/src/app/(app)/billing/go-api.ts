// Billing REST client: calls Go backend endpoint with cookie credentials.
export async function goBillingPost<T>(path: string, body: unknown): Promise<T | null> {
  try {
    const res = await fetch(path, {
      method: 'POST',
      credentials: 'include',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify(body ?? {}),
    });
    if (!res.ok) {
      const errData = await res.json().catch(() => null);
      return errData as T;
    }
    return (await res.json()) as T;
  } catch {
    return null;
  }
}
