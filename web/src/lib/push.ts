/**
 * 云磁统一推送中心客户端适配（docs/推送中心方案.md）
 * 登录后登记设备令牌，退出登录时注销令牌。
 */

function getDeviceId(): string {
  if (typeof window === 'undefined') return '';
  const KEY = 'beacon_device_id';
  let id = localStorage.getItem(KEY);
  if (!id) {
    id = 'bcn_dev_' + Math.random().toString(36).slice(2) + Date.now().toString(36);
    localStorage.setItem(KEY, id);
  }
  return id;
}

export function getPlatformToken(): string {
  if (typeof window === 'undefined') return '';
  let token = localStorage.getItem('beacon_platform_token') || sessionStorage.getItem('beacon_platform_token') || '';
  if (!token && typeof document !== 'undefined') {
    const match = document.cookie.match(/(?:^|;\s*)beacon_platform_token=([^;]+)/);
    if (match) {
      token = decodeURIComponent(match[1]);
      try {
        localStorage.setItem('beacon_platform_token', token);
      } catch {
        // ignore
      }
    }
  }
  return token;
}

export async function registerPushDevice(platformToken?: string): Promise<boolean> {
  if (typeof window === 'undefined') return false;
  try {
    const token = platformToken || getPlatformToken();
    if (!token) return false;

    const deviceId = getDeviceId();
    const isDesktop = Boolean((window as any).__TAURI__);
    const platform = isDesktop ? 'macos' : 'web';
    
    // 生成/获取本端设备凭据标识
    const pushTokenKey = 'beacon_push_token';
    let pushToken = localStorage.getItem(pushTokenKey);
    if (!pushToken) {
      pushToken = 'token_' + deviceId + '_' + Date.now().toString(16);
      localStorage.setItem(pushTokenKey, pushToken);
    }

    const payload = {
      platform,
      provider: 'fcm',
      token: pushToken,
      device_id: deviceId,
      locale: navigator.language || 'zh-CN',
      app_version: '1.3.85',
    };

    const res = await fetch('https://id.iyunci.cn/v1/msg/devices', {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        Authorization: 'Bearer ' + token,
      },
      body: JSON.stringify(payload),
    });

    return res.ok;
  } catch {
    return false;
  }
}

export async function unregisterPushDevice(platformToken?: string): Promise<void> {
  if (typeof window === 'undefined') return;
  try {
    const token = platformToken || getPlatformToken();
    const pushToken = localStorage.getItem('beacon_push_token');
    if (!token || !pushToken) return;

    await fetch('https://id.iyunci.cn/v1/msg/devices', {
      method: 'DELETE',
      headers: {
        'Content-Type': 'application/json',
        Authorization: 'Bearer ' + token,
      },
      body: JSON.stringify({
        provider: 'fcm',
        token: pushToken,
      }),
    });
  } catch {
    // ignore
  } finally {
    try {
      localStorage.removeItem('beacon_platform_token');
      sessionStorage.removeItem('beacon_platform_token');
    } catch {
      // ignore
    }
  }
}
