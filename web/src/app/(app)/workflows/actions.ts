import { api } from '@/lib/api';

export async function actInstallWorkflow(templateId: string) {
  return await api.post('/api/app/workflows/install', { templateId });
}

export async function actUninstallWorkflow(templateId: string) {
  return await api.post('/api/app/workflows/uninstall', { templateId });
}

export async function actEnableRoutine(templateId: string, index: number) {
  return await api.post('/api/app/workflows/enable-routine', { templateId, index });
}

export async function actLedgerWrite(slug: string, key: string, value: string) {
  return await api.post('/api/app/workflows/ledger/write', { slug, key, value });
}

export async function actLedgerClearSeen(slug: string) {
  return await api.post('/api/app/workflows/ledger/clear-seen', { slug });
}

export async function actSetWorkflowPersona(templateId: string, persona: string) {
  return await api.post('/api/app/workflows/persona', { templateId, persona });
}

export async function actCreateWorkflow(input: {
  name: string;
  description?: string;
  emoji?: string;
  persona?: string;
  steps: unknown;
  requires?: string;
  mode?: string;
  agentConfig?: unknown;
}) {
  return await api.post('/api/app/workflows/create', input);
}

export async function actDeleteWorkflow(templateId: string) {
  return await api.post('/api/app/workflows/delete', { templateId });
}

export async function actExportWorkflow(templateId: string) {
  return await api.post('/api/app/workflows/export', { templateId });
}

export async function actImportWorkflow(jsonText: string) {
  return await api.post('/api/app/workflows/import', { json: jsonText });
}

export async function actStartWorkflow(input: { templateId: string; inputPayload?: Record<string, unknown> }) {
  return await api.post('/api/app/workflows/start', input);
}

export async function actReadWorkflowRun(runId: string) {
  return await api.post('/api/app/workflows/read-run', { runId });
}
