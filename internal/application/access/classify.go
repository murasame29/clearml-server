package access

import (
	"strings"

	"github.com/clearml/clearml-server/internal/model"
)

// The endpoint classification of docs/auth/rbac.md §3.2 and §3.4. Every endpoint of docs/compat/endpoints.json is
// listed here as entity checks (Access), company-wide data or open; classify_test.go fails on an unlisted one.

type class struct {
	rules    []model.Access
	scope    string
	reshapes bool
}

func rule(kind, field, level, mode string) model.Access {
	return model.Access{Kind: kind, Field: field, Level: level, Mode: mode}
}

const (
	view   = model.AccessLevelView
	edit   = model.AccessLevelEdit
	manage = model.AccessLevelManage
)

func taskOf(field, level string) model.Access { return rule(model.AccessTask, field, level, "") }
func modelOf(field, level string) model.Access {
	return rule(model.AccessModel, field, level, "")
}
func projectOf(field, level string) model.Access {
	return rule(model.AccessProject, field, level, "")
}
func named(field, level string) model.Access {
	return rule(model.AccessProjectName, field, level, "")
}
func many(kind, field, level string) model.Access {
	return rule(kind, field, level, model.AccessModeMany)
}
func filter(kind, field, level string) model.Access {
	return rule(kind, field, level, model.AccessModeFilter)
}

func checks(rules ...model.Access) class { return class{rules: rules} }
func reshaping(rules ...model.Access) class {
	return class{rules: rules, reshapes: true}
}

var (
	company = class{scope: model.AccessScopeCompany}
	admin   = class{scope: model.AccessScopeAdmin}
	open    = class{scope: model.AccessScopeOpen}
)

// classes maps an endpoint name to its class.
var classes = buildClasses()

func buildClasses() map[string]class {
	m := map[string]class{}
	set := func(c class, names ...string) {
		for _, n := range names {
			m[n] = c
		}
	}

	// tasks: single task writes, then the many-style batch operations that report per-item failures.
	set(checks(taskOf("task", edit)),
		"tasks.add_or_update_artifacts", "tasks.add_or_update_model", "tasks.close", "tasks.completed",
		"tasks.failed", "tasks.started", "tasks.stopped", "tasks.stop", "tasks.ping", "tasks.publish", "tasks.reset",
		"tasks.set_requirements", "tasks.delete", "tasks.dequeue", "tasks.enqueue", "tasks.edit_configuration",
		"tasks.edit_hyper_params", "tasks.edit_runtime", "tasks.delete_artifacts", "tasks.delete_configuration",
		"tasks.delete_hyper_params", "tasks.delete_models")
	set(checks(many(model.AccessTask, "ids", edit)),
		"tasks.archive_many", "tasks.delete_many", "tasks.dequeue_many", "tasks.enqueue_many",
		"tasks.publish_many", "tasks.reset_many", "tasks.stop_many", "tasks.unarchive_many")
	set(checks(filter(model.AccessTask, "ids", edit)), "tasks.make_public", "tasks.make_private", "tasks.update_tags")
	set(checks(filter(model.AccessTask, "tasks", edit)), "tasks.archive")
	set(checks(taskOf("task", edit), projectOf("project", edit), taskOf("parent", view)), "tasks.edit", "tasks.update")
	set(checks(projectOf("project", edit), taskOf("parent", view)), "tasks.create")
	set(reshaping(taskOf("task", view), projectOf("new_task_project", edit), named("new_project_name", edit),
		taskOf("new_task_parent", view)), "tasks.clone")
	set(reshaping(filter(model.AccessTask, "ids", edit), projectOf("project", edit), named("project_name", edit)), "tasks.move")
	set(checks(rule(model.AccessTask, "task", edit, model.AccessModeBatch)), "tasks.update_batch")
	set(checks(taskOf("task", view)), "tasks.get_by_id")
	set(checks(filter(model.AccessTask, "tasks", view)),
		"tasks.get_configuration_names", "tasks.get_configurations", "tasks.get_hyper_params")
	set(company, "tasks.get_all", "tasks.get_all_ex", "tasks.get_by_id_ex", "tasks.get_types")
	set(open, "tasks.validate")

	// models
	set(checks(modelOf("model", edit)),
		"models.add_or_update_metadata", "models.delete_metadata", "models.delete", "models.set_ready")
	set(checks(modelOf("model", edit), projectOf("project", edit)), "models.edit", "models.update")
	set(checks(many(model.AccessModel, "ids", edit)),
		"models.archive_many", "models.delete_many", "models.publish_many", "models.unarchive_many")
	set(checks(filter(model.AccessModel, "ids", edit)), "models.make_public", "models.make_private", "models.update_tags")
	set(reshaping(filter(model.AccessModel, "ids", edit), projectOf("project", edit), named("project_name", edit)), "models.move")
	set(checks(projectOf("project", edit)), "models.create")
	set(checks(modelOf("model", view)), "models.get_by_id")
	set(checks(taskOf("task", view)), "models.get_by_task_id")
	set(checks(taskOf("task", edit)), "models.update_for_task")
	set(checks(filter(model.AccessProject, "projects", view)), "models.get_frameworks")
	set(company, "models.get_all", "models.get_all_ex", "models.get_by_id_ex")

	// events: the task field names a model when the request sets model_events.
	eventTask := func(field, level, mode string) model.Access { return rule(model.AccessTaskOrModel, field, level, mode) }
	set(checks(eventTask("task", view, "")),
		"events.debug_images", "events.download_task_log", "events.get_debug_image_sample", "events.get_plot_sample",
		"events.get_scalar_metric_data", "events.get_scalar_metrics_and_variants", "events.get_task_events",
		"events.get_task_latest_scalar_values", "events.get_task_log", "events.get_task_plots",
		"events.get_vector_metrics_and_variants", "events.next_debug_image_sample", "events.next_plot_sample",
		"events.scalar_metrics_iter_histogram", "events.scalar_metrics_iter_raw", "events.vector_metrics_iter_histogram")
	set(checks(eventTask("tasks", view, model.AccessModeFilter)),
		"events.get_multi_task_metrics", "events.get_multi_task_plots", "events.get_task_metrics",
		"events.get_task_single_value_metrics", "events.multi_task_scalar_metrics_iter_histogram")
	set(checks(eventTask("metrics[].task", view, "")), "events.plots")
	set(checks(eventTask("task", edit, model.AccessModeBatch)), "events.add", "events.add_batch")
	set(checks(taskOf("task", edit)), "events.clear_task_log", "events.delete_for_task")
	set(checks(modelOf("model", edit)), "events.delete_for_model")
	set(company, "events.clear_scroll")

	// projects
	set(checks(projectOf("project", view)),
		"projects.get_by_id", "projects.validate_delete", "projects.get_hyper_parameters", "projects.get_model_metadata_keys")
	set(reshaping(projectOf("project", manage)), "projects.delete")
	set(reshaping(projectOf("project", manage), rule(model.AccessParentName, "name", edit, "")), "projects.update")
	set(reshaping(projectOf("project", manage), named("new_location", edit)), "projects.move")
	set(reshaping(projectOf("project", manage), projectOf("destination_project", edit)), "projects.merge")
	set(reshaping(rule(model.AccessParentName, "name", edit, "")), "projects.create")
	set(checks(filter(model.AccessProject, "ids", manage)), "projects.make_public", "projects.make_private")
	set(checks(projectOf("project", view), rule(model.AccessTaskOrModel, "ids", view, model.AccessModeFilter)),
		"projects.get_unique_metric_variants")
	set(checks(filter(model.AccessProject, "projects", view)),
		"projects.get_hyperparam_values", "projects.get_model_metadata_values", "projects.get_model_tags",
		"projects.get_project_tags", "projects.get_task_tags", "projects.get_task_parents", "projects.get_user_names")
	set(company, "projects.get_all", "projects.get_all_ex")

	// reports are tasks of type report.
	set(checks(projectOf("project", edit)), "reports.create")
	set(checks(taskOf("task", edit)), "reports.archive", "reports.delete", "reports.publish", "reports.unarchive", "reports.update")
	set(reshaping(taskOf("task", edit), projectOf("project", edit), named("project_name", edit)), "reports.move")
	set(company, "reports.get_all_ex", "reports.get_tags", "reports.get_task_data")

	// pipelines
	set(checks(projectOf("project", edit), taskOf("ids", edit)), "pipelines.delete_runs")
	set(checks(taskOf("task", edit)), "pipelines.start_pipeline")

	// queues and workers are company-wide; their changes are for admins (docs/auth/rbac.md §1.7).
	set(admin, "queues.create", "queues.update", "queues.delete", "queues.add_or_update_metadata",
		"queues.delete_metadata", "queues.clear_queue")
	// clearml-agent registers and reports with the API key of an ordinary user.
	set(company, "workers.register", "workers.unregister", "workers.status_report")
	set(checks(taskOf("task", edit)), "queues.add_task", "queues.remove_task", "queues.move_task_backward",
		"queues.move_task_forward", "queues.move_task_to_back", "queues.move_task_to_front", "queues.move_task_to_queue")
	set(company, "queues.get_all", "queues.get_all_ex", "queues.get_by_id", "queues.get_default", "queues.get_next_task",
		"queues.get_num_entries", "queues.get_queue_metrics", "queues.peek_task",
		"workers.get_activity_report", "workers.get_all", "workers.get_count", "workers.get_metric_keys", "workers.get_stats")

	set(company, "organization.download_for_get_all", "organization.get_entities_count",
		"organization.get_project_workloads", "organization.get_tags", "organization.prepare_download_for_get_all",
		"serving.container_status_report", "serving.get_endpoint_details", "serving.get_endpoint_metrics_history",
		"serving.get_endpoints", "serving.get_loading_instances", "serving.register_container",
		"serving.unregister_container",
		"users.create", "users.delete", "users.get_all", "users.get_all_ex", "users.get_by_id",
		"users.get_current_user", "users.get_preferences", "users.set_preferences", "users.update")
	set(open, "organization.get_user_companies",
		"auth.create_credentials", "auth.create_user", "auth.edit_credentials", "auth.edit_user", "auth.fixed_users_mode",
		"auth.get_credentials", "auth.get_token_for_user", "auth.login", "auth.logout", "auth.revoke_credentials",
		"auth.validate_token", "login.logout", "login.supported_modes", "debug.ping",
		"server.config", "server.endpoints", "server.get_stats", "server.info", "server.report_stats_option",
		"storage.get_settings", "storage.reset_settings", "storage.set_settings")
	return m
}

// Annotate sets Access, Scope and Reshapes of the endpoint from the classification.
func Annotate(ep model.Endpoint) model.Endpoint {
	c, ok := classes[ep.Name]
	if !ok {
		return ep
	}
	ep.Access = c.rules
	ep.Scope = c.scope
	ep.Reshapes = c.reshapes
	return ep
}

// Classes returns the endpoint names with their class: "entity" (checks), "company" or "open"; admin counts as company.
func Classes() map[string]string {
	out := make(map[string]string, len(classes))
	for name, c := range classes {
		switch {
		case len(c.rules) > 0:
			out[name] = "entity"
		case c.scope == model.AccessScopeOpen:
			out[name] = "open"
		default:
			out[name] = "company"
		}
	}
	return out
}

func isMutatingRule(a model.Access) bool {
	return !strings.EqualFold(a.Level, view)
}
