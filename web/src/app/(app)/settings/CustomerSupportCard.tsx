import React from 'react';
import { Card } from '@/components/ui';
import { Icon } from '@/components/icons';
import { useI18n } from '@/lib/i18n';
import { getPlatformToken } from '@/lib/push';

export function CustomerSupportCard({ lang: propLang }: { lang?: string } = {}) {
  const { lang: ctxLang } = useI18n();
  const lang = propLang || ctxLang;
  const isEn = lang === 'en';

  const supportUrl = 'https://id.iyunci.cn/support?app_id=beacon&from=settings';

  const handleOpenSupport = () => {
    // 若本地存在统一账号 token，附带以便自动登录
    const token = getPlatformToken();
    const finalUrl = token ? `${supportUrl}&token=${encodeURIComponent(token)}` : supportUrl;
    window.open(finalUrl, '_blank', 'noopener,noreferrer');
  };

  return (
    <Card
      title={isEn ? 'Customer Support' : '在线客服与帮助'}
      sub={isEn ? '24/7 AI Assistance & Dedicated Human Support' : '云磁统一智能客服 · 常见问题解答与人工工单协同'}
      action={
        <button
          type="button"
          onClick={handleOpenSupport}
          className="btn btn-sm btn-primary"
          style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}
        >
          <Icon.chat size={14} /> {isEn ? 'Contact Support' : '联系在线客服'}
        </button>
      }
      style={{ marginBottom: 16 }}
    >
      <div style={{ padding: '6px 0' }}>
        <p className="small muted" style={{ lineHeight: 1.6, margin: '0 0 12px' }}>
          {isEn
            ? 'Have questions about hotlist parsing, competitor tracking, billing, or plugin setup? Click "Contact Support" to start a chat with our intelligent assistant or connect with our support team.'
            : '遇到热榜抓取、竞对监控、账号套餐、开票退款或浏览器扩展安装等疑问？点击上方「联系在线客服」，由云磁 AI 助手实时秒级解答；复杂问题可一键转接人工专员处理。'}
        </p>

        <div className="grid grid-3" style={{ gap: 12 }}>
          <div
            style={{
              background: 'var(--surface-2)',
              padding: 12,
              borderRadius: 8,
              border: '1px solid var(--surface-3, rgba(255,255,255,0.06))',
            }}
          >
            <div className="row" style={{ gap: 6, alignItems: 'center', fontWeight: 600, fontSize: 13, marginBottom: 4 }}>
              <span>⚡</span> {isEn ? 'Instant AI Replies' : '7×24 小时即时解答'}
            </div>
            <div className="tiny muted">
              {isEn ? 'Trained on Beacon knowledge base with instant responses' : '内置烽火台全套操作知识库，常见功能与指令秒回'}
            </div>
          </div>

          <div
            style={{
              background: 'var(--surface-2)',
              padding: 12,
              borderRadius: 8,
              border: '1px solid var(--surface-3, rgba(255,255,255,0.06))',
            }}
          >
            <div className="row" style={{ gap: 6, alignItems: 'center', fontWeight: 600, fontSize: 13, marginBottom: 4 }}>
              <span>👨‍💻</span> {isEn ? 'Dedicated Team' : '人工专员跟进'}
            </div>
            <div className="tiny muted">
              {isEn ? 'Working days 09:00 - 21:00 (CST)' : '工作日 09:00 - 21:00 在线，工单进度飞书与微信自动提醒'}
            </div>
          </div>

          <div
            style={{
              background: 'var(--surface-2)',
              padding: 12,
              borderRadius: 8,
              border: '1px solid var(--surface-3, rgba(255,255,255,0.06))',
            }}
          >
            <div className="row" style={{ gap: 6, alignItems: 'center', fontWeight: 600, fontSize: 13, marginBottom: 4 }}>
              <span>💰</span> {isEn ? 'Transparent Refund' : '极速自助售后'}
            </div>
            <div className="tiny muted">
              {isEn ? 'Self-service refund at id.iyunci.cn/account' : '支持在账号中心一键办理退款与发票申请，透明安心'}
            </div>
          </div>
        </div>
      </div>
    </Card>
  );
}
