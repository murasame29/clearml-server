// Command launcher runs ClearML tasks as Kueue-admitted Kubernetes Jobs.
// It is the only component that talks to the Kubernetes API; the apiserver only writes launch requests to Mongo.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"go.mongodb.org/mongo-driver/v2/mongo"

	"github.com/clearml/clearml-server/internal/application/launcher"
	"github.com/clearml/clearml-server/internal/application/tasklifecycle"
	"github.com/clearml/clearml-server/internal/config"
	"github.com/clearml/clearml-server/internal/infrastructure/clock"
	"github.com/clearml/clearml-server/internal/infrastructure/database"
	"github.com/clearml/clearml-server/internal/infrastructure/kubernetes"
	"github.com/clearml/clearml-server/internal/infrastructure/mongo/launchstore"
	mongotasklifecycle "github.com/clearml/clearml-server/internal/infrastructure/mongo/tasklifecycle"
)

const envPrefix = "CLEARML_LAUNCHER_"

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	slog.SetDefault(logger)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	database.ConfigureMongo(cfg.Mongo)
	client, err := database.ConnectMongo(ctx, cfg.Mongo.BackendURI)
	if err != nil {
		return err
	}
	defer disconnect(client)
	backend := client.Database(database.BackendName(cfg.Mongo.BackendURI))

	namespaces := splitList(envOr(envPrefix+"NAMESPACES", os.Getenv("POD_NAMESPACE")))
	if len(namespaces) == 0 {
		return fmt.Errorf("%sNAMESPACES or POD_NAMESPACE must name the namespaces holding the LocalQueues", envPrefix)
	}
	kube, err := kubernetes.New(kubernetes.Config{
		Kubeconfig:   os.Getenv("KUBECONFIG"),
		Namespaces:   namespaces,
		TemplateDir:  envOr(envPrefix+"TEMPLATE_DIR", "/etc/clearml/launcher/templates"),
		KueueVersion: os.Getenv(envPrefix + "KUEUE_API_VERSION"),
		APIHost:      os.Getenv(envPrefix + "AGENT_API_HOST"),
		WebHost:      os.Getenv(envPrefix + "AGENT_WEB_HOST"),
		FilesHost:    os.Getenv(envPrefix + "AGENT_FILES_HOST"),
	})
	if err != nil {
		return err
	}

	store := launchstore.New(backend, nil)
	indexCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	err = launchstore.EnsureIndexes(indexCtx, backend)
	cancel()
	if err != nil {
		return err
	}

	owner, _ := os.Hostname()
	l := launcher.New(launcher.Deps{
		Catalog:  store,
		Requests: store,
		Kube:     kube,
		Tasks:    newTasks(backend, cfg, logger),
		Logger:   logger,
		Config: launcher.Config{
			Owner:        owner,
			Lease:        durationEnv(envPrefix+"LEASE", 30*time.Second),
			SyncInterval: durationEnv(envPrefix+"SYNC_INTERVAL", 5*time.Second),
			DefaultQueue: os.Getenv(envPrefix + "DEFAULT_QUEUE"),
			Namespaces:   namespaces,
		},
	})
	logger.Info("launcher started", "namespaces", namespaces)
	err = l.Run(ctx)
	logger.Info("launcher stopped")
	return err
}

// tasks fails tasks through the task lifecycle service so status history and project timestamps stay consistent.
type tasks struct {
	svc *tasklifecycle.Service
}

func newTasks(backend *mongo.Database, cfg config.Config, logger *slog.Logger) *tasks {
	repos := mongotasklifecycle.NewRepositories(backend, cfg.AsyncDel.FileserverPrefixes(), clock.NowFunc(nil))
	return &tasks{svc: tasklifecycle.NewService(tasklifecycle.Deps{
		Tasks: repos.Tasks, Models: repos.Models, Projects: repos.Projects, URLs: repos.URLs,
		Config: tasklifecycle.DefaultConfig(), Logger: logger,
	})}
}

func (t *tasks) FailActive(ctx context.Context, company, taskID, reason, message string) (bool, error) {
	return t.svc.FailActive(ctx, tasklifecycle.Actor{Company: company, UserID: "__launcher__", UserName: "launcher"}, taskID, reason, message)
}

func disconnect(c *mongo.Client) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = c.Disconnect(ctx)
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func durationEnv(key string, fallback time.Duration) time.Duration {
	if d, err := time.ParseDuration(os.Getenv(key)); err == nil && d > 0 {
		return d
	}
	return fallback
}

func splitList(s string) []string {
	var out []string
	for part := range strings.SplitSeq(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}
