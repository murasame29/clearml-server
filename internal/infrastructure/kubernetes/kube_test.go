package kubernetes

import (
	"os"
	"path/filepath"
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	kubefake "k8s.io/client-go/kubernetes/fake"

	"github.com/clearml/clearml-server/internal/application/launcher/domain"
)

const template = `
apiVersion: batch/v1
kind: Job
spec:
  ttlSecondsAfterFinished: 60
  template:
    spec:
      containers:
        - name: task
          image: clearml-agent:test
          env:
            - name: CLEARML_API_ACCESS_KEY
              valueFrom:
                secretKeyRef: {name: clearml-agent, key: access_key}
            - name: CLEARML_API_HOST
              value: from-template
`

func newKube(t *testing.T, objects ...runtime.Object) (*Kube, *kubefake.Clientset) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "default.yaml"), []byte(template), 0o600); err != nil {
		t.Fatal(err)
	}
	cs := kubefake.NewSimpleClientset()
	scheme := runtime.NewScheme()
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(scheme,
		map[schema.GroupVersionResource]string{{Group: "kueue.x-k8s.io", Version: "v1beta2", Resource: "localqueues"}: "LocalQueueList"}, objects...)
	return NewWithClients(Config{Namespaces: []string{"ml"}, TemplateDir: dir, APIHost: "http://api", WebHost: "http://web"}, cs, dyn), cs
}

func TestCreateJobSuspendedWithKueueLabelAndAgentCommand(t *testing.T) {
	k, cs := newKube(t)
	spec := domain.JobSpec{Name: "clearml-t1-2", Namespace: "ml", LocalQueue: "gpu", TaskID: "t1", Company: "acme", Seq: 2}
	if err := k.CreateJob(t.Context(), spec); err != nil {
		t.Fatal(err)
	}
	if err := k.CreateJob(t.Context(), spec); err != nil {
		t.Fatalf("a retried launch must find its Job: %v", err)
	}
	job, err := cs.BatchV1().Jobs("ml").Get(t.Context(), "clearml-t1-2", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if job.Spec.Suspend == nil || !*job.Spec.Suspend {
		t.Fatal("the Job must be created suspended so that Kueue admits it")
	}
	if job.Labels[LabelKueue] != "gpu" || job.Labels[LabelTask] != "t1" || job.Labels[LabelCompany] != "acme" || job.Labels[LabelSeq] != "2" {
		t.Fatalf("labels = %v", job.Labels)
	}
	if job.Annotations[AnnotationTask] != "t1" || job.Spec.TTLSecondsAfterFinished == nil {
		t.Fatalf("annotations = %v", job.Annotations)
	}
	c := job.Spec.Template.Spec.Containers[0]
	if c.Image != "clearml-agent:test" || c.Command[0] != "clearml-agent" || len(c.Args) != 3 || c.Args[2] != "t1" {
		t.Fatalf("container = %+v", c)
	}
	if *job.Spec.BackoffLimit != 0 || job.Spec.Template.Spec.RestartPolicy != corev1.RestartPolicyNever {
		t.Fatal("a failed task must not be retried by Kubernetes")
	}
	env := map[string]corev1.EnvVar{}
	for _, e := range c.Env {
		env[e.Name] = e
	}
	if env["CLEARML_API_HOST"].Value != "from-template" || env["CLEARML_WEB_HOST"].Value != "http://web" || env["CLEARML_TASK_ID"].Value != "t1" {
		t.Fatalf("env = %+v", env)
	}
	if _, has := env["CLEARML_FILES_HOST"]; has {
		t.Fatal("unset hosts must not be injected")
	}
	if env["CLEARML_API_ACCESS_KEY"].ValueFrom == nil || env["CLEARML_API_ACCESS_KEY"].Value != "" {
		t.Fatal("credentials stay in the template as Secret references")
	}
}

func TestCreateJobWithoutTemplateFails(t *testing.T) {
	k, _ := newKube(t)
	k.cfg.TemplateDir = t.TempDir()
	if err := k.CreateJob(t.Context(), domain.JobSpec{Name: "x", Namespace: "ml", LocalQueue: "gpu", TaskID: "t"}); err == nil {
		t.Fatal("expected an error")
	}
}

func TestQueueSpecificTemplateWins(t *testing.T) {
	k, cs := newKube(t)
	other := "apiVersion: batch/v1\nkind: Job\nspec:\n  template:\n    spec:\n      containers:\n        - name: task\n          image: special\n"
	if err := os.WriteFile(filepath.Join(k.cfg.TemplateDir, "gpu.yaml"), []byte(other), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := k.CreateJob(t.Context(), domain.JobSpec{Name: "j", Namespace: "ml", LocalQueue: "gpu", TaskID: "t", Seq: 1}); err != nil {
		t.Fatal(err)
	}
	job, _ := cs.BatchV1().Jobs("ml").Get(t.Context(), "j", metav1.GetOptions{})
	if job.Spec.Template.Spec.Containers[0].Image != "special" {
		t.Fatalf("image = %s", job.Spec.Template.Spec.Containers[0].Image)
	}
}

func TestListJobsPhasesAndDeleteJobs(t *testing.T) {
	k, cs := newKube(t)
	mk := func(name, task, seq string, cond ...batchv1.JobCondition) {
		j := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "ml", Labels: map[string]string{LabelManagedBy: ManagedByValue, LabelTask: task, LabelSeq: seq}}}
		j.Status.Conditions = cond
		if _, err := cs.BatchV1().Jobs("ml").Create(t.Context(), j, metav1.CreateOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	mk("a", "t1", "1")
	mk("b", "t1", "2", batchv1.JobCondition{Type: batchv1.JobFailed, Status: corev1.ConditionTrue, Reason: "DeadlineExceeded", Message: "too slow"})
	mk("c", "t2", "1", batchv1.JobCondition{Type: batchv1.JobComplete, Status: corev1.ConditionTrue})
	if _, err := cs.BatchV1().Jobs("ml").Create(t.Context(), &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: "foreign", Namespace: "ml"}}, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	jobs, err := k.ListJobs(t.Context())
	if err != nil || len(jobs) != 3 {
		t.Fatalf("jobs = %+v, %v", jobs, err)
	}
	phases := map[string]domain.JobPhase{}
	for _, j := range jobs {
		phases[j.Name] = j.Phase
	}
	if phases["a"] != domain.JobActive || phases["b"] != domain.JobFailed || phases["c"] != domain.JobSucceeded {
		t.Fatalf("phases = %v", phases)
	}
	if err := k.DeleteJobs(t.Context(), "t1", 2); err != nil {
		t.Fatal(err)
	}
	left, _ := cs.BatchV1().Jobs("ml").List(t.Context(), metav1.ListOptions{})
	if len(left.Items) != 3 {
		t.Fatalf("only the superseded Job of t1 must go: %d left", len(left.Items))
	}
	if err := k.DeleteJobs(t.Context(), "t1", 0); err != nil {
		t.Fatal(err)
	}
	left, _ = cs.BatchV1().Jobs("ml").List(t.Context(), metav1.ListOptions{})
	if len(left.Items) != 2 {
		t.Fatalf("%d left", len(left.Items))
	}
}

func TestListLocalQueues(t *testing.T) {
	lq := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "kueue.x-k8s.io/v1beta2", "kind": "LocalQueue",
		"metadata": map[string]any{"name": "gpu", "namespace": "ml"},
	}}
	k, _ := newKube(t, lq)
	qs, err := k.ListLocalQueues(t.Context())
	if err != nil || len(qs) != 1 || qs[0].Namespace != "ml" || qs[0].LocalQueue != "gpu" {
		t.Fatalf("queues = %+v, %v", qs, err)
	}
}
