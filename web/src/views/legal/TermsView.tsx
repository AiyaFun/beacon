import React from 'react';
import Link from 'next/link';
import { LEGAL_VERSION } from '@/lib/legal';
import { PublicHeader } from '@/components/PublicHeader';

export default function TermsView() {
  return (
    <div className="public-page">
      <PublicHeader />
      <main className="legal-shell">
        <article className="card legal-card legal-article">
      <h1>服务条款</h1>
      <p className="small muted">版本 {LEGAL_VERSION} · 生效日期 2026 年 8 月 16 日</p>

      <h2>一、服务概述</h2>
      <p>
        烽火台（以下简称&quot;本平台&quot;）为内容创作者提供跨平台热点聚合、AI 选题推荐、
        合规检测、创作辅助等 SaaS 服务。使用本平台服务即表示您同意受本条款约束。
      </p>

      <h2>二、账号与安全</h2>
      <ul>
        <li>您通过手机号注册和登录，每个手机号对应一个独立工作区。</li>
        <li>您有责任保管好手机号和验证码，因保管不善导致的账号安全问题由您自行承担。</li>
        <li>一经发现异常登录，请立即联系我们处理。</li>
      </ul>

      <h2>三、服务内容与限制</h2>
      <h3>3.1 AI 辅助服务</h3>
      <ul>
        <li>AI 推荐和生成的内容仅供参考，不构成任何专业建议。</li>
        <li>您对使用 AI 辅助创作的内容负有最终审核责任。</li>
        <li>AI 生成的内容须遵守《人工智能生成合成内容标识办法》的标识要求。</li>
      </ul>

      <h3>3.2 合规检测</h3>
      <ul>
        <li>合规检测基于词库和 AI 语义分析，检测结果仅供参考，不保证涵盖所有违规风险。</li>
        <li>发布内容前，您仍需自行确认符合目标平台的最新社区规范和相关法律法规。</li>
      </ul>

      <h3>3.3 数据采集与合理使用</h3>
      <ul>
        <li>外部数据来源于第三方持牌服务商、公开接口或您本人浏览器主动读取的公开信息。</li>
        <li>您应确保自己的采集行为符合目标平台协议与法律法规，仅用于自身创作分析，不得转售或公开传播。</li>
        <li>若被采集账号的权利人要求停止采集，可通过被监控账号移除申请提出，平台将在核实后停止采集并删除已有数据。</li>
      </ul>

      <h2>四、用户行为规范</h2>
      <p>使用本平台时，您不得：</p>
      <ul>
        <li>利用平台从事违反法律法规或侵犯他人合法权益的活动。</li>
        <li>生成或传播违法违规、色情低俗、虚假欺诈等不良内容。</li>
        <li>通过技术手段恶意干扰平台正常运行或突破使用限制。</li>
        <li>未经授权获取、使用或传播其他用户的数据。</li>
      </ul>

      <h2>五、知识产权</h2>
      <p>
        您在平台上输入、保存和导出的原创内容作品知识产权归您所有。
        平台系统的软件著作权、外观设计及商标归烽火台所有。
      </p>

      <h2>六、免责声明</h2>
      <p>
        平台按&quot;现状&quot;提供服务。因不可抗力、基础网络故障、第三方平台接口变动或模型能力限制导致的
        服务中断或数据偏差，平台在法律允许范围内予以免责。
      </p>

      <div className="legal-nav" style={{ marginTop: 32, paddingTop: 16, borderTop: '1px solid var(--surface-2)' }}>
        <Link href="/legal/privacy">隐私政策</Link>
        <span style={{ margin: '0 8px', color: 'var(--muted, #94a3b8)' }}>·</span>
        <Link href="/legal/payment">付款与订阅协议</Link>
        <span style={{ margin: '0 8px', color: 'var(--muted, #94a3b8)' }}>·</span>
        <Link href="/legal/data-request">被监控账号移除申请 →</Link>
      </div>
        </article>
      </main>
    </div>
  );
}
