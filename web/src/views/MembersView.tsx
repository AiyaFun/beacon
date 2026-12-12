import React, { useState, useEffect } from 'react';
import { api } from '@/lib/api';
import { useSession } from '@/lib/session';
import { useI18n } from '@/lib/i18n';
import { Card, Stat, Empty } from '@/components/ui';
import { Icon } from '@/components/icons';
import { HubHeader } from '@/components/HubHeader';
import { InviteForm } from '../app/(app)/members/InviteForm';
import { InviteRow } from '../app/(app)/members/InviteRow';
import { MemberRow } from '../app/(app)/members/MemberRow';

export default function MembersView() {
  const { lang, dict } = useI18n();
  const isEn = lang === 'en';
  const { session } = useSession();

  const [loading, setLoading] = useState(true);
  const [data, setData] = useState<any>(null);
  const [error, setError] = useState('');

  const loadData = async () => {
    try {
      setLoading(true);
      const res = await api.get('/api/app/members');
      if (res && res.ok !== false) {
        setData(res);
      }
    } catch (err: any) {
      setError(err?.message || '加载成员失败');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    loadData();
  }, []);

  const members = data?.members || [];
  const invites = data?.invites || [];
  const activeCount = members.filter((m: any) => m.status === 'active').length;
  const canManage = data?.canManage ?? (session?.role === 'owner' || session?.role === 'admin');

  return (
    <div style={{ maxWidth: 1000, margin: '0 auto', paddingBottom: 40 }}>
      <HubHeader
        title={isEn ? 'Members & Permissions' : '成员与权限'}
        hint={
          isEn
            ? 'Invite team members and manage role-based access · Owner cannot be removed or demoted'
            : '邀请协作者并按角色分权 · 所有者不可被移除或降级，权限变更即刻生效'
        }
        action={
          <span className="badge badge-brand">
            <Icon.users size={13} /> {isEn ? 'My Role: ' : '我的角色：'}
            {session?.role || 'member'}
          </span>
        }
      />

      {error && <div className="banner error" style={{ marginBottom: 16 }}>{error}</div>}

      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(200px, 1fr))', gap: 16, marginBottom: 24 }}>
        <Stat label={isEn ? 'Total Members' : '成员总数'} value={String(members.length)} hint={isEn ? 'Includes deactivated' : '含已停用'} />
        <Stat label={isEn ? 'Active Members' : '活跃成员'} value={String(activeCount)} hint={isEn ? 'Able to log in' : '可正常登录'} />
        <Stat label={isEn ? 'Pending Invites' : '待处理邀请'} value={String(invites.length)} hint={isEn ? 'Valid for 7 days' : '7 天有效期'} />
      </div>

      {canManage && (
        <div style={{ marginBottom: 24 }}>
          <Card title={isEn ? 'Invite Member' : '邀请成员'} sub={isEn ? 'Generate an invite link with specified role' : '生成专属邀请链接或定向邀请手机号'}>
            <InviteForm roles={['admin', 'editor', 'viewer']} lang={lang} />
          </Card>
        </div>
      )}

      {invites.length > 0 && (
        <div style={{ marginBottom: 24 }}>
          <Card title={isEn ? 'Pending Invites' : '待处理邀请'} sub={isEn ? 'Active invitation tokens' : '等待受邀人接受的邀请链接'}>
            <div className="table-wrap">
              <table className="table">
                <thead>
                  <tr>
                    <th>{isEn ? 'Target' : '受邀人'}</th>
                    <th>{isEn ? 'Role' : '授予角色'}</th>
                    <th>{isEn ? 'Invited By' : '邀请人'}</th>
                    <th>{isEn ? 'Expires' : '有效期限'}</th>
                    <th>{isEn ? 'Action' : '操作'}</th>
                  </tr>
                </thead>
                <tbody>
                  {invites.map((inv: any) => (
                    <InviteRow key={inv.id} invite={inv} inviterName={inv.inviterName || '管理员'} canManage={canManage} lang={lang} />
                  ))}
                </tbody>
              </table>
            </div>
          </Card>
        </div>
      )}

      <div style={{ marginBottom: 24 }}>
        <Card title={isEn ? 'Member List' : '成员列表'} sub={isEn ? 'All members of this workspace' : '当前工作区的所有协作者'}>
          {members.length === 0 ? (
            <Empty text={isEn ? 'No members found.' : '暂无成员'} />
          ) : (
            <div className="table-wrap">
              <table className="table">
                <thead>
                  <tr>
                    <th>{isEn ? 'Name' : '姓名'}</th>
                    <th>{isEn ? 'Phone' : '手机号'}</th>
                    <th>{isEn ? 'Role' : '角色'}</th>
                    <th>{isEn ? 'Status' : '状态'}</th>
                    <th>{isEn ? 'Joined At' : '加入时间'}</th>
                    {canManage && <th>{isEn ? 'Action' : '操作'}</th>}
                  </tr>
                </thead>
                <tbody>
                  {members.map((m: any) => (
                    <MemberRow
                      key={m.id}
                      member={m}
                      currentMemberId={session?.memberId || ''}
                      canManage={canManage}
                      canIssueLoginLink={false}
                      roles={['admin', 'editor', 'viewer']}
                      lang={lang}
                    />
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </Card>
      </div>
    </div>
  );
}
