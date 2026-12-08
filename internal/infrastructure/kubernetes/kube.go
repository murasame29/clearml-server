// Package kubernetes implements the launcher's Kubernetes port with client-go.
// Kueue is reached through the dynamic client, so the Kueue Go module is not a dependency.
package kubernetes

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/yaml"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/utils/ptr"

	"github.com/clearml/clearml-server/internal/application/launcher/domain"
)

// Labels and annotations of the Jobs the launcher creates.
const (
	LabelManagedBy = "app.kubernetes.io/managed-by"
	ManagedByValue = "clearml-launcher"
	LabelTask      = "clearml.io/task-id"
	LabelCompany   = "clearml.io/company-id"
	LabelSeq       = "clearml.io/enqueue-seq"
	LabelKueue     = "kueue.x-k8s.io/queue-name"
	AnnotationTask = "clearml.io/task-id"
)

// Config holds the cluster-facing settings.
type Config struct {
	// Kubeconfig is empty inside a cluster.
	Kubeconfig string
	Namespaces []string
	// TemplateDir holds <localqueue>.yaml Job templates and a default.yaml fallback.
	TemplateDir string
	// KueueVersion is the served version of kueue.x-k8s.io LocalQueues.
	KueueVersion string
	// APIHost, WebHost and FilesHost are passed to the agent as non-secret environment.
	APIHost, WebHost, FilesHost string
}

// Kube implements domain.Kube.
type Kube struct {
	cfg    Config
	client kubernetes.Interface
	dyn    dynamic.Interface
}

var _ domain.Kube = (*Kube)(nil)

// New connects to the cluster described by the in-cluster config or the kubeconfig.
func New(cfg Config) (*Kube, error) {
	var rc *rest.Config
	var err error
	if cfg.Kubeconfig != "" {
		rc, err = clientcmd.BuildConfigFromFlags("", cfg.Kubeconfig)
	} else {
		rc, err = rest.InClusterConfig()
	}
	if err != nil {
		return nil, fmt.Errorf("kubernetes config: %w", err)
	}
	client, err := kubernetes.NewForConfig(rc)
	if err != nil {
		return nil, fmt.Errorf("kubernetes client: %w", err)
	}
	dyn, err := dynamic.NewForConfig(rc)
	if err != nil {
		return nil, fmt.Errorf("kubernetes dynamic client: %w", err)
	}
	return NewWithClients(cfg, client, dyn), nil
}

// NewWithClients builds a Kube on existing clients.
func NewWithClients(cfg Config, client kubernetes.Interface, dyn dynamic.Interface) *Kube {
	if cfg.KueueVersion == "" {
		cfg.KueueVersion = "v1beta2"
	}
	return &Kube{cfg: cfg, client: client, dyn: dyn}
}

func (k *Kube) localQueues() schema.GroupVersionResource {
	return schema.GroupVersionResource{Group: "kueue.x-k8s.io", Version: k.cfg.KueueVersion, Resource: "localqueues"}
}

// ListLocalQueues lists the LocalQueues of the configured namespaces.
func (k *Kube) ListLocalQueues(ctx context.Context) ([]domain.Queue, error) {
	var out []domain.Queue
	for _, ns := range k.cfg.Namespaces {
		list, err := k.dyn.Resource(k.localQueues()).Namespace(ns).List(ctx, metav1.ListOptions{})
		if err != nil {
			return nil, fmt.Errorf("list localqueues in %s: %w", ns, err)
		}
		for _, item := range list.Items {
			out = append(out, domain.Queue{Namespace: item.GetNamespace(), LocalQueue: item.GetName()})
		}
	}
	return out, nil
}

// template reads the Job template of the LocalQueue on every launch so ConfigMap updates apply without a restart.
func (k *Kube) template(localQueue string) (*batchv1.Job, error) {
	for _, name := range []string{localQueue + ".yaml", "default.yaml"} {
		raw, err := os.ReadFile(filepath.Join(k.cfg.TemplateDir, name))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("read job template %s: %w", name, err)
		}
		var job batchv1.Job
		if err := yaml.Unmarshal(raw, &job); err != nil {
			return nil, fmt.Errorf("parse job template %s: %w", name, err)
		}
		return &job, nil
	}
	return nil, fmt.Errorf("no job template for local queue %q and no default.yaml in %s", localQueue, k.cfg.TemplateDir)
}

// BuildJob renders the Job of a request from the template. The template owns image, resources and credentials;
// the launcher only adds identity, the Kueue queue, and the agent command, and never writes a secret value.
func BuildJob(tmpl *batchv1.Job, spec domain.JobSpec, cfg Config) (*batchv1.Job, error) {
	job := tmpl.DeepCopy()
	if len(job.Spec.Template.Spec.Containers) == 0 {
		return nil, errors.New("job template has no container")
	}
	job.APIVersion, job.Kind = "batch/v1", "Job"
	job.Name, job.Namespace = spec.Name, spec.Namespace
	job.GenerateName = ""
	if job.Labels == nil {
		job.Labels = map[string]string{}
	}
	if job.Annotations == nil {
		job.Annotations = map[string]string{}
	}
	job.Labels[LabelManagedBy] = ManagedByValue
	job.Labels[LabelTask] = spec.TaskID
	job.Labels[LabelCompany] = spec.Company
	job.Labels[LabelSeq] = strconv.FormatInt(spec.Seq, 10)
	job.Labels[LabelKueue] = spec.LocalQueue
	job.Annotations[AnnotationTask] = spec.TaskID
	// Kueue unsuspends the Job once the workload is admitted.
	job.Spec.Suspend = ptr.To(true)
	if job.Spec.BackoffLimit == nil {
		job.Spec.BackoffLimit = ptr.To(int32(0))
	}
	pod := &job.Spec.Template
	if pod.Labels == nil {
		pod.Labels = map[string]string{}
	}
	pod.Labels[LabelTask] = spec.TaskID
	if pod.Spec.RestartPolicy == "" {
		pod.Spec.RestartPolicy = corev1.RestartPolicyNever
	}
	c := &pod.Spec.Containers[0]
	if len(c.Command) == 0 {
		c.Command = []string{"clearml-agent"}
	}
	c.Args = []string{"execute", "--id", spec.TaskID}
	for name, value := range map[string]string{
		"CLEARML_TASK_ID": spec.TaskID, "CLEARML_API_HOST": cfg.APIHost,
		"CLEARML_WEB_HOST": cfg.WebHost, "CLEARML_FILES_HOST": cfg.FilesHost,
	} {
		if value != "" {
			c.Env = setEnv(c.Env, name, value)
		}
	}
	return job, nil
}

// setEnv keeps a value the template already defines, which may come from a Secret.
func setEnv(env []corev1.EnvVar, name, value string) []corev1.EnvVar {
	for _, e := range env {
		if e.Name == name {
			return env
		}
	}
	return append(env, corev1.EnvVar{Name: name, Value: value})
}

// CreateJob creates the suspended Job.
func (k *Kube) CreateJob(ctx context.Context, spec domain.JobSpec) error {
	tmpl, err := k.template(spec.LocalQueue)
	if err != nil {
		return err
	}
	job, err := BuildJob(tmpl, spec, k.cfg)
	if err != nil {
		return err
	}
	_, err = k.client.BatchV1().Jobs(spec.Namespace).Create(ctx, job, metav1.CreateOptions{})
	if apierrors.IsAlreadyExists(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("create job %s/%s: %w", spec.Namespace, spec.Name, err)
	}
	return nil
}

// ListJobs lists the Jobs the launcher created in the configured namespaces.
func (k *Kube) ListJobs(ctx context.Context) ([]domain.Job, error) {
	var out []domain.Job
	for _, ns := range k.cfg.Namespaces {
		list, err := k.client.BatchV1().Jobs(ns).List(ctx, metav1.ListOptions{LabelSelector: LabelManagedBy + "=" + ManagedByValue})
		if err != nil {
			return nil, fmt.Errorf("list jobs in %s: %w", ns, err)
		}
		for i := range list.Items {
			j := &list.Items[i]
			seq, _ := strconv.ParseInt(j.Labels[LabelSeq], 10, 64)
			job := domain.Job{Name: j.Name, Namespace: j.Namespace, TaskID: j.Labels[LabelTask], Seq: seq, Phase: domain.JobActive}
			for _, c := range j.Status.Conditions {
				if c.Status != corev1.ConditionTrue {
					continue
				}
				switch c.Type {
				case batchv1.JobComplete, batchv1.JobSuccessCriteriaMet:
					job.Phase = domain.JobSucceeded
				case batchv1.JobFailed:
					job.Phase, job.Reason, job.Message = domain.JobFailed, c.Reason, c.Message
				}
			}
			out = append(out, job)
		}
	}
	return out, nil
}

// DeleteJobs removes the task's Jobs whose Seq differs from keepSeq. Pods go with their Job in the background.
func (k *Kube) DeleteJobs(ctx context.Context, taskID string, keepSeq int64) error {
	sel := LabelManagedBy + "=" + ManagedByValue + "," + LabelTask + "=" + taskID
	policy := metav1.DeletePropagationBackground
	for _, ns := range k.cfg.Namespaces {
		list, err := k.client.BatchV1().Jobs(ns).List(ctx, metav1.ListOptions{LabelSelector: sel})
		if err != nil {
			return fmt.Errorf("list jobs of task %s in %s: %w", taskID, ns, err)
		}
		for i := range list.Items {
			j := &list.Items[i]
			if keepSeq != 0 && j.Labels[LabelSeq] == strconv.FormatInt(keepSeq, 10) {
				continue
			}
			err := k.client.BatchV1().Jobs(ns).Delete(ctx, j.Name, metav1.DeleteOptions{PropagationPolicy: &policy})
			if err != nil && !apierrors.IsNotFound(err) {
				return fmt.Errorf("delete job %s/%s: %w", ns, j.Name, err)
			}
		}
	}
	return nil
}
