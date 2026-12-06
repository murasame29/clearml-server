import { api } from '../../../lib/api';
import type { RunResult } from './RunDialog';

export type ManyResult = { succeeded?: { id: string }[]; failed?: { id: string; error?: { msg?: string } }[] };

/** Archives runs or versions. */
export const archiveMany = (ids: string[], includeSteps: boolean) =>
  api<ManyResult>('tasks.archive_many', { ids, include_pipeline_steps: includeSteps });

/** Restores runs or versions from the archive. */
export const unarchiveMany = (ids: string[]) => api<ManyResult>('tasks.unarchive_many', { ids });

/** Aborts runs. */
export const stopMany = (ids: string[], includeSteps: boolean) =>
  api<ManyResult>('tasks.stop_many', { ids, include_pipeline_steps: includeSteps });

/** Publishes versions. */
export const publishMany = (ids: string[]) => api<ManyResult>('tasks.publish_many', { ids });

/** Enqueues runs. */
export const enqueueMany = (ids: string[], queue: string) =>
  api<ManyResult & { queue_watched?: boolean }>('tasks.enqueue_many', { ids, queue, validate_tasks: true });

/** Lists queued or running steps of runs. */
export async function runningChildren(parents: string[]): Promise<{ id: string; name: string }[]> {
  const res = await api<{ tasks: { id: string; name: string }[] }>('tasks.get_all_ex', {
    page_size: 2000,
    only_fields: ['name', 'status'],
    status: ['queued', 'in_progress'],
    parent: parents,
  });
  return res.tasks ?? [];
}

/** Deletes pipeline runs. */
export async function deleteRuns(ids: string[], project: string): Promise<{ failed: { name: string; message: string }[] }> {
  const res = await api<ManyResult>('pipelines.delete_runs', { ids, project, include_pipeline_steps: true });
  return { failed: (res.failed ?? []).map((item) => ({ name: item.id, message: item.error?.msg ?? 'Failed' })) };
}

/** Deletes dataset versions. */
export async function deleteVersions(ids: string[], deleteArtifacts: boolean): Promise<{ failed: { name: string; message: string }[] }> {
  const res = await api<ManyResult>('tasks.delete_many', {
    ids,
    delete_external_artifacts: deleteArtifacts,
    delete_output_models: deleteArtifacts,
    return_file_urls: true,
    force: true,
  });
  return { failed: (res.failed ?? []).map((item) => ({ name: item.id, message: item.error?.msg ?? 'Failed' })) };
}

/** Adds or removes tags. */
export const updateTags = (items: { id: string; tags: string[] }[]) =>
  api('tasks.update_batch', { items: items.map((item) => ({ task: item.id, tags: item.tags })) });

/** Starts a new pipeline run. */
export async function startPipeline(result: RunResult) {
  return api<{ pipeline: string; queue_watched?: boolean; new_project?: { id: string } }>('pipelines.start_pipeline', {
    task: result.task,
    queue: result.queue,
    args: result.args,
    verify_watched_queue: true,
    ...(result.createNewPipeline && result.new_project_name ? { new_project_name: result.new_project_name } : {}),
    ...(result.createNewPipeline && result.new_pipeline_name ? { new_pipeline_name: result.new_pipeline_name } : {}),
    ...(result.createNewPipeline && result.new_pipeline_version != null ? { new_pipeline_version: result.new_pipeline_version } : {}),
  });
}

/** Downloads rows as a CSV file. */
export function downloadCsv(filename: string, rows: string[][]) {
  const escape = (value: string) => `"${String(value ?? '').replace(/"/g, '""')}"`;
  const blob = new Blob([rows.map((row) => row.map(escape).join(',')).join('\n')], { type: 'text/csv;charset=utf-8' });
  const url = URL.createObjectURL(blob);
  const link = document.createElement('a');
  link.href = url;
  link.download = filename;
  link.click();
  URL.revokeObjectURL(url);
}
