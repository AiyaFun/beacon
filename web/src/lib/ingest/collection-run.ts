export type CollectionScope = 'self' | 'rival';

export type CollectionChannel =
  | 'plugin_home'
  | 'plugin_backend'
  | 'plugin_recipe'
  | 'local_browser'
  | 'desktop'
  | 'server'
  | 'import'
  | 'manual';

export const CHANNEL_LABEL: Record<CollectionChannel, string> = {
  plugin_home: '插件·主页',
  plugin_backend: '插件·后台',
  plugin_recipe: '插件·配方',
  local_browser: '本机浏览器',
  desktop: '桌面客户端执行器',
  server: '服务端定时',
  import: '文件导入',
  manual: '页面手动',
};

export const CHANNEL_LABEL_EN: Record<CollectionChannel, string> = {
  plugin_home: 'Plugin · Homepage',
  plugin_backend: 'Plugin · Studio',
  plugin_recipe: 'Plugin · Recipe',
  local_browser: 'Local Browser',
  desktop: 'Desktop Collector',
  server: 'Server Scheduled',
  import: 'File Import',
  manual: 'Manual Entry',
};

export const SCOPE_LABEL: Record<CollectionScope, string> = {
  self: '自有账号',
  rival: '竞对账号',
};

export type CollectionRunRow = {
  id: string;
  scope: string;
  platform: string;
  targetId: string | null;
  targetName: string;
  channel: string;
  ranAt: Date | string;
  coveredFrom: Date | string | null;
  coveredTo: Date | string | null;
  items: number;
  created: number;
  updated: number;
  note: string | null;
};
