package compat

import "time"

// ScenarioCases returns stateful, authenticated end-to-end scenarios. Each
// scenario creates resources on both targets and captures the per-target IDs
// so follow-up requests address the same logical resources. The {{run}}
// placeholder is replaced with a per-run unique suffix. Every step must return
// 200 on the reference unless it declares ExpectStatus.
func ScenarioCases() []Case {
	return withDefaultStatus(scenarioCases(), 200)
}

func withDefaultStatus(cases []Case, status int) []Case {
	for i := range cases {
		if cases[i].ExpectStatus == 0 {
			cases[i].ExpectStatus = status
		}
		cases[i].After = withDefaultStatus(cases[i].After, status)
	}
	return cases
}

const compatFramework = "compat-framework"

func scenarioCases() []Case {
	// The two servers hold different pre-existing models, so only the scenario's framework is checked.
	ignoredFrameworks := []string{"data.frameworks"}
	return []Case{
		{
			Name: "auth get credentials", Path: "/auth.get_credentials", Body: map[string]any{},
		},
		{
			Name: "project lifecycle",
			Path: "/projects.create",
			Body: map[string]any{
				"name": "compat-project-{{run}}", "description": "compat", "tags": []any{"a"}, "system_tags": []any{"custom"},
			},
			Capture: map[string]string{"pid": "data.id"},
			After: []Case{
				{Name: "project get by id", Path: "/projects.get_by_id", Body: map[string]any{"project": "{{pid}}"}},
				{Name: "project update", Path: "/projects.update", Body: map[string]any{
					"project": "{{pid}}", "description": "updated", "tags": []any{"b"},
				}},
				{Name: "project get all ex", Path: "/projects.get_all_ex", Body: map[string]any{
					"id": []any{"{{pid}}"}, "include_stats": true, "include_dataset_stats": true,
				}},
				{Name: "project tags", Path: "/projects.get_project_tags", Body: map[string]any{"projects": []any{"{{pid}}"}}},
				{Name: "project delete", Path: "/projects.delete", Body: map[string]any{
					"project": "{{pid}}", "force": true, "delete_contents": true,
				}},
			},
		},
		{
			Name: "task lifecycle",
			Path: "/projects.create",
			Body: map[string]any{"name": "compat-task-project-{{run}}", "description": ""},
			Capture: map[string]string{
				"task_pid": "data.id",
			},
			After: []Case{
				{Name: "task create", Path: "/tasks.create", Body: map[string]any{
					"name": "compat-task-{{run}}", "type": "training", "project": "{{task_pid}}",
					"tags": []any{"t"}, "hyperparams": map[string]any{
						"Args": map[string]any{
							"lr": map[string]any{"section": "Args", "name": "lr", "value": "0.1"},
						},
					},
				}, Capture: map[string]string{"tid": "data.id"}},
				{Name: "task get by id", Path: "/tasks.get_by_id", Body: map[string]any{"task": "{{tid}}"}},
				{Name: "task update", Path: "/tasks.update", Body: map[string]any{
					"task": "{{tid}}", "comment": "updated", "tags": []any{"t2"},
				}},
				{Name: "task get all ex", Path: "/tasks.get_all_ex", Body: map[string]any{
					"id": []any{"{{tid}}"}, "order_by": []any{"-hyperparams.Args.lr"},
				}},
				{Name: "task edit hyper params", Path: "/tasks.edit_hyper_params", Body: map[string]any{
					"task": "{{tid}}", "hyperparams": []any{
						map[string]any{"section": "Args", "name": "lr", "value": "0.2"},
					},
				}},
				{Name: "task get hyper params", Path: "/tasks.get_hyper_params", Body: map[string]any{
					"tasks": []any{"{{tid}}"},
				}},
				{Name: "task get types", Path: "/tasks.get_types", Body: map[string]any{"projects": []any{"{{task_pid}}"}}},
				{Name: "task started", Path: "/tasks.started", Body: map[string]any{"task": "{{tid}}"}},
				{Name: "task stopped", Path: "/tasks.stopped", Body: map[string]any{"task": "{{tid}}"}},
				{Name: "task close", Path: "/tasks.close", Body: map[string]any{"task": "{{tid}}"}},
				{Name: "task delete", Path: "/tasks.delete", Body: map[string]any{"task": "{{tid}}", "force": true}},
				{Name: "task project delete", Path: "/projects.delete", Body: map[string]any{
					"project": "{{task_pid}}", "force": true, "delete_contents": true,
				}},
			},
		},
		{
			Name: "model lifecycle",
			Path: "/models.create",
			Body: map[string]any{
				"name": "compat-model-{{run}}", "uri": "file:///tmp/model", "ready": false, "labels": map[string]any{"a": 1}, "tags": []any{"x"},
				"framework": compatFramework,
			},
			Capture: map[string]string{"mid": "data.id"},
			After: []Case{
				{Name: "model get by id", Path: "/models.get_by_id", Body: map[string]any{"model": "{{mid}}"}},
				{Name: "model update", Path: "/models.update", Body: map[string]any{
					"model": "{{mid}}", "iteration": 1, "labels": map[string]any{"b": 2},
				}},
				{Name: "model set ready", Path: "/models.set_ready", Body: map[string]any{"model": "{{mid}}"}},
				{Name: "model publish many", Path: "/models.publish_many", Body: map[string]any{"ids": []any{"{{mid}}"}}},
				{Name: "model add metadata", Path: "/models.add_or_update_metadata", Body: map[string]any{
					"model": "{{mid}}", "metadata": []any{
						map[string]any{"key": "k", "value": "v", "type": "str"},
					},
				}},
				{
					Name: "model get frameworks", Path: "/models.get_frameworks", Body: map[string]any{},
					IgnorePaths: ignoredFrameworks, Contains: map[string]any{"data.frameworks": compatFramework},
				},
				{Name: "model delete", Path: "/models.delete", Body: map[string]any{"model": "{{mid}}"}},
			},
		},
		{
			Name: "queue lifecycle",
			Path: "/queues.create",
			Body: map[string]any{"name": "compat-queue-{{run}}", "display_name": "Compat"},
			Capture: map[string]string{
				"qid": "data.id",
			},
			After: []Case{
				{Name: "queue get by id", Path: "/queues.get_by_id", Body: map[string]any{"queue": "{{qid}}"}},
				{Name: "queue update", Path: "/queues.update", Body: map[string]any{
					"queue": "{{qid}}", "display_name": "Compat2",
				}},
				{Name: "queue task create", Path: "/tasks.create", Body: map[string]any{
					"name": "compat-queue-task-{{run}}", "type": "training",
				}, Capture: map[string]string{"qtid": "data.id"}},
				{Name: "queue add task", Path: "/queues.add_task", Body: map[string]any{
					"queue": "{{qid}}", "task": "{{qtid}}",
				}},
				{Name: "queue num entries", Path: "/queues.get_num_entries", Body: map[string]any{"queue": "{{qid}}"}},
				{Name: "queue peek", Path: "/queues.peek_task", Body: map[string]any{"queue": "{{qid}}"}},
				{Name: "queue remove task", Path: "/queues.remove_task", Body: map[string]any{
					"queue": "{{qid}}", "task": "{{qtid}}",
				}},
				{Name: "queue clear", Path: "/queues.clear_queue", Body: map[string]any{"queue": "{{qid}}"}},
				{Name: "queue task delete", Path: "/tasks.delete", Body: map[string]any{"task": "{{qtid}}", "force": true}},
				{Name: "queue delete", Path: "/queues.delete", Body: map[string]any{"queue": "{{qid}}"}},
			},
		},
		{
			Name: "events lifecycle",
			Path: "/projects.create",
			Body: map[string]any{"name": "compat-events-project-{{run}}", "description": ""},
			Capture: map[string]string{
				"event_pid": "data.id",
			},
			After: []Case{
				{Name: "events task create", Path: "/tasks.create", Body: map[string]any{
					"name": "compat-events-task-{{run}}", "type": "training", "project": "{{event_pid}}",
				}, Capture: map[string]string{"etid": "data.id"}},
				{Name: "events add log", Path: "/events.add", Body: map[string]any{
					"task": "{{etid}}", "type": "log", "msg": "hello", "level": "info",
				}},
				{Name: "events add scalar", Path: "/events.add", Body: map[string]any{
					"task": "{{etid}}", "type": "training_stats_scalar", "metric": "m", "variant": "v", "value": 1.5, "iter": 1,
				}},
				{Name: "events add batch", Path: "/events.add_batch", RawBody: eventsBatchBody, Headers: map[string]string{"Content-Type": "application/json-lines"}},
				{Name: "events get task log", Path: "/events.get_task_log", Wait: 2 * time.Second, Body: map[string]any{"task": "{{etid}}"}},
				{Name: "events get task log batch", Path: "/events.get_task_log", Body: map[string]any{
					"task": "{{etid}}", "batch_size": 3, "navigate_earlier": false,
				}},
				{Name: "events scalar histogram", Path: "/events.scalar_metrics_iter_histogram", Body: map[string]any{
					"task": "{{etid}}", "samples": 3, "key": "iter",
				}},
				{Name: "events scalar histogram all", Path: "/events.scalar_metrics_iter_histogram", Body: map[string]any{
					"task": "{{etid}}",
				}},
				{Name: "events get task metrics", Path: "/events.get_task_metrics", Body: map[string]any{
					"tasks": []any{"{{etid}}"}, "event_type": "training_stats_scalar",
				}},
				{Name: "events task delete", Path: "/tasks.delete", Body: map[string]any{"task": "{{etid}}", "force": true}},
				{Name: "events project delete", Path: "/projects.delete", Body: map[string]any{
					"project": "{{event_pid}}", "force": true, "delete_contents": true,
				}},
			},
		},
		{
			Name: "worker lifecycle",
			Path: "/workers.register",
			Body: map[string]any{"worker": "compat-worker-{{run}}", "timeout": 60, "tags": []any{"compat-{{run}}"}},
			After: []Case{
				{Name: "worker get all", Path: "/workers.get_all", Body: map[string]any{
					"last_seen": 60, "tags": []any{"compat-{{run}}"},
				}, IgnorePaths: []string{"data.workers[0].ip"}},
				{Name: "worker status report", Path: "/workers.status_report", Body: map[string]any{
					"worker": "compat-worker-{{run}}", "timestamp": 1700000000000,
				}},
				{Name: "worker unregister", Path: "/workers.unregister", Body: map[string]any{"worker": "compat-worker-{{run}}"}},
			},
		},
		{
			Name: "server info", Path: "/server.info", Body: map[string]any{},
		},
		{
			Name: "server set report stats option", Path: "/server.report_stats_option", Body: map[string]any{"enabled": false},
		},
		{
			Name: "server report stats option", Path: "/server.report_stats_option", Body: map[string]any{},
		},
		{
			Name: "users current", Path: "/users.get_current_user", Body: map[string]any{},
		},
		{
			Name: "storage settings", Path: "/storage.get_settings", Body: map[string]any{},
		},
		{
			Name: "organization entities", Path: "/organization.get_entities_count", Body: map[string]any{},
		},
	}
}

// eventsBatchBody holds scalars over several iterations (fractional and tiny values) and a few log lines.
const eventsBatchBody = `{"task":"{{etid}}","type":"training_stats_scalar","metric":"loss","variant":"train","value":0.5,"iter":0}
{"task":"{{etid}}","type":"training_stats_scalar","metric":"loss","variant":"train","value":0.25,"iter":1}
{"task":"{{etid}}","type":"training_stats_scalar","metric":"loss","variant":"train","value":1.25e-7,"iter":2}
{"task":"{{etid}}","type":"training_stats_scalar","metric":"loss","variant":"train","value":3,"iter":5}
{"task":"{{etid}}","type":"training_stats_scalar","metric":"loss","variant":"val","value":0.1,"iter":2}
{"task":"{{etid}}","type":"training_stats_scalar","metric":"loss","variant":"val","value":0.30000000000000004,"iter":9}
{"task":"{{etid}}","type":"log","msg":"line one","level":"info","timestamp":1700000000001}
{"task":"{{etid}}","type":"log","msg":"line two \u00e9","level":"warning","timestamp":1700000000002}
{"task":"{{etid}}","type":"log","msg":"line three","level":"error","timestamp":1700000000002}
{"task":"{{etid}}","type":"log","msg":"line four","level":"info","timestamp":1700000000003}
`
