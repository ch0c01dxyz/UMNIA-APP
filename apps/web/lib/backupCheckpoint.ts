// Keep the upload limit in sync with archiveLimits in the Business API.
export function backupLimitMiB(scope: string): number {
  return ['finance.basic', 'finance.advanced', 'all.data'].includes(scope) ? 21 : 8
}

// Labels stay in the local filename. Never serialize the signed archive again.
export function checkpointName(label: string): string {
  return label.trim().replace(/[^a-zA-Z0-9]+/g, '-').slice(0, 48).replace(/^-|-$/g, '')
}

// The server checks the signature and scope. Read the same bytes for display.
export async function archiveTime(blob: Blob, workspace: string, scope: string) {
  const data = JSON.parse(await blob.text())
  if (data?.format !== 'umnia.workspace.v1' || data.workspace_id !== workspace || data.module !== scope ||
    typeof data.created_at !== 'string' || !Number.isFinite(Date.parse(data.created_at))) {
    throw new Error('Invalid archive metadata')
  }
  return data.created_at as string
}
