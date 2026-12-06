import { mkdir, writeFile } from 'node:fs/promises';
import path from 'node:path';
import { apiChecked, basicAuthFor } from './api';

export type Seed = {
  loginMode: 'simple' | 'password';
  projectId: string;
  projectName: string;
  taskId: string;
  taskName: string;
  modelId: string;
  modelName: string;
  queueId: string;
  queueName: string;
  reportId: string;
  reportName: string;
  pipelineId: string;
  pipelineName: string;
  endpointName: string;
};

/** Seeds the project, task, model, queue, report, pipeline and endpoint the specs use. */
export default async function globalSetup(): Promise<void> {
  const modes = await apiChecked<{ basic: { enabled: boolean } }>('login.supported_modes', {});
  const loginMode: Seed['loginMode'] = modes.basic.enabled ? 'password' : 'simple';
  const login = await apiChecked<{ token: string }>('auth.login', {}, basicAuthFor(loginMode));
  const call = <T>(endpoint: string, body: Record<string, unknown>, token: string) => apiChecked<T>(endpoint, body, `Bearer ${token}`);
  const token = login.token;
  const suffix = `${Date.now()}`;
  const projectName = `e2e-ui-project-${suffix}`;
  const taskName = `e2e-ui-experiment-${suffix}`;
  const modelName = `e2e-ui-model-${suffix}`;
  const queueName = `e2e-ui-queue-${suffix}`;
  const reportName = `e2e-ui-report-${suffix}`;
  const pipelineName = `e2e-ui-pipeline-${suffix}`;
  const endpointName = `e2e-ui-endpoint-${suffix}`;

  const project = await call<{ id: string }>('projects.create', {
    name: projectName,
    description: 'End-to-end verification project for the React ClearML UI.',
    tags: ['e2e', 'react-ui'],
  }, token);
  const task = await call<{ id: string }>('tasks.create', {
    name: taskName,
    type: 'training',
    project: project.id,
    comment: 'Seeded experiment for browser end-to-end coverage.',
    tags: ['e2e'],
    hyperparams: {
      General: {
        learning_rate: { section: 'General', name: 'learning_rate', value: '0.001' },
        epochs: { section: 'General', name: 'epochs', value: '10' },
      },
    },
    configuration: {
      config: { name: 'config', type: 'dictionary', value: '{"optimizer":"adam"}' },
    },
    script: {
      repository: 'https://github.com/example/ml.git',
      entry_point: 'train.py',
      working_dir: '.',
      binary: 'python3',
    },
  }, token);
  await call('tasks.started', { task: task.id }, token);
  await call('events.add', {
    task: task.id,
    type: 'training_stats_scalar',
    metric: 'accuracy',
    variant: 'train',
    iter: 0,
    value: 0.72,
  }, token);
  await call('events.add', {
    task: task.id,
    type: 'training_stats_scalar',
    metric: 'accuracy',
    variant: 'train',
    iter: 1,
    value: 0.91,
  }, token);
  await call('events.add', {
    task: task.id,
    type: 'plot',
    metric: 'confusion',
    variant: 'test',
    iter: 0,
    plot_str: JSON.stringify({ data: [{ x: [0, 1], y: [1, 3], type: 'scatter' }], layout: { title: 'E2E plot' } }),
  }, token);
  await call('events.add', {
    task: task.id,
    type: 'training_debug_image',
    metric: 'debug',
    variant: 'sample',
    iter: 0,
    url: 'https://placehold.co/320x180/png',
  }, token);
  await call('events.add', {
    task: task.id,
    type: 'log',
    msg: 'E2E console output: training started',
    level: 'info',
    worker: 'e2e-worker',
  }, token);

  const model = await call<{ id: string }>('models.create', {
    name: modelName,
    uri: 'file:///tmp/e2e-model.bin',
    framework: 'PyTorch',
    project: project.id,
    task: task.id,
    ready: true,
    tags: ['e2e'],
  }, token);
  const queue = await call<{ id: string }>('queues.create', {
    name: queueName,
    display_name: 'E2E Queue',
    tags: ['e2e'],
  }, token);
  const report = await call<{ id: string }>('reports.create', {
    name: reportName,
    project: project.id,
    comment: 'Seeded report for browser coverage.',
  }, token);
  await call('reports.update', {
    task: report.id,
    report: '# E2E Report\n\nThis report is rendered from **Markdown**.\n\n| Metric | Value |\n| --- | ---: |\n| accuracy | 0.91 |\n',
  }, token);
  // Same layout the SDK PipelineController creates: a hidden "<project>/.pipelines/<name>" project.
  await call('projects.create', {
    name: `${projectName}/.pipelines`,
    system_tags: ['hidden'],
    description: '',
  }, token);
  const pipelineProject = await call<{ id: string }>('projects.create', {
    name: `${projectName}/.pipelines/${pipelineName}`,
    system_tags: ['hidden', 'pipeline'],
    description: 'E2E pipeline project',
  }, token);
  const pipeline = await call<{ id: string }>('tasks.create', {
    name: pipelineName,
    type: 'controller',
    project: pipelineProject.id,
    system_tags: ['pipeline'],
    comment: 'E2E pipeline controller',
    configuration: {
      Pipeline: { name: 'Pipeline', type: 'dictionary', value: 'stage_train {\n  base_task_id = "' + task.id + '"\n}' },
    },
  }, token);
  await call('serving.register_container', {
    container_id: `e2e-container-${suffix}`,
    endpoint_name: endpointName,
    endpoint_url: `http://127.0.0.1:9999/${endpointName}`,
    model_name: modelName,
    model_version: '1',
    timeout: 3600,
  }, token);

  const seed: Seed = {
    loginMode,
    projectId: project.id,
    projectName,
    taskId: task.id,
    taskName,
    modelId: model.id,
    modelName,
    queueId: queue.id,
    queueName,
    reportId: report.id,
    reportName,
    pipelineId: pipeline.id,
    pipelineName,
    endpointName,
  };
  const outputDir = path.join(process.cwd(), 'test-results');
  await mkdir(outputDir, { recursive: true });
  await writeFile(path.join(outputDir, 'seed.json'), JSON.stringify(seed, null, 2));
}
