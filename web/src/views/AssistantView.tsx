import React, { useState, useEffect } from 'react';
import Link from 'next/link';
import { api } from '@/lib/api';
import { useI18n } from '@/lib/i18n';
import { HubHeader } from '@/components/HubHeader';
import { Icon } from '@/components/icons';
import { AgentPanel } from '../app/(app)/assistant/AgentPanel';

export default function AssistantView() {
  const { lang } = useI18n();
  const isEn = lang === 'en';

  const [runId, setRunId] = useState<string | null>(null);
  const [tools, setTools] = useState<any[]>([]);

  useEffect(() => {
    if (typeof window !== 'undefined') {
      const sp = new URLSearchParams(window.location.search);
      setRunId(sp.get('run'));
    }

    // Load available tools
    api.get('/api/app/assistant/overview').then((res) => {
      if (res && res.tools) {
        setTools(res.tools);
      }
    }).catch(() => {});
  }, []);

  return (
    <div style={{ maxWidth: 1000, margin: '0 auto', paddingBottom: 40 }}>
      <HubHeader
        title={isEn ? 'Execution View' : '执行过程'}
        hint={
          isEn
            ? 'Follow one run: what it called, where it is waiting for you, what it finished.'
            : '看某一次执行：它调了什么、停在哪等你、最后做成了什么。'
        }
        action={
          <span className="row" style={{ gap: 8 }}>
            <Link href="/" className="btn btn-sm btn-primary">
              <Icon.home size={13} /> {isEn ? 'Today' : '回「今天」'}
            </Link>
            <Link href="/runs" className="btn btn-sm">
              {isEn ? 'All runs' : '全部记录'}
            </Link>
          </span>
        }
      />

      <AgentPanel
        tools={tools}
        initialRunId={runId}
      />
    </div>
  );
}
