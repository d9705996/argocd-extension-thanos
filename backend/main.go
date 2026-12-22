package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/kazmkorkmaz/argocd-extension-thanos/backend/internal/kube"
	"github.com/kazmkorkmaz/argocd-extension-thanos/backend/internal/metrics"
	"github.com/kazmkorkmaz/argocd-extension-thanos/backend/internal/server"
	"github.com/kazmkorkmaz/argocd-extension-thanos/backend/internal/thanos"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("startup", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	kc, err := kube.New()
	if err != nil {
		return err
	}

	headers, err := server.ParseMap(os.Getenv("THANOS_HEADERS"))
	if err != nil {
		return errors.New("THANOS_HEADERS: " + err.Error())
	}
	tc, err := thanos.New(thanos.Config{
		URL:                os.Getenv("THANOS_URL"),
		TokenFile:          os.Getenv("THANOS_TOKEN_FILE"),
		CAFile:             os.Getenv("THANOS_CA_FILE"),
		InsecureSkipVerify: os.Getenv("THANOS_INSECURE_SKIP_VERIFY") == "true",
		Headers:            headers,
		Timeout:            durationEnv("THANOS_TIMEOUT", 30*time.Second),
		MaxConcurrent:      intEnv("THANOS_MAX_CONCURRENT", 8),
	})
	if err != nil {
		return err
	}

	labels, err := metrics.LabelsFor(os.Getenv("K8S_LABEL_STYLE"))
	if err != nil {
		return err
	}
	alertSource := os.Getenv("ALERT_SOURCE")
	if alertSource != "" && alertSource != "prometheus" && alertSource != "grafana" {
		return errors.New("ALERT_SOURCE must be prometheus or grafana")
	}
	grafanaAlerts := alertSource == "grafana"
	panels, err := metrics.LoadPanelsFor(os.Getenv("PANELS_FILE"), labels, grafanaAlerts)
	if err != nil {
		return err
	}

	values, err := server.ParseMap(os.Getenv("CLUSTERS"))
	if err != nil {
		return errors.New("CLUSTERS: " + err.Error())
	}
	label, ok := os.LookupEnv("CLUSTER_LABEL")
	if !ok {
		label = "cluster"
	}
	names := server.ParseList(orDefault(os.Getenv("ALLOWED_CLUSTER_NAMES"), server.InClusterName))
	clusters := server.ClusterMap{
		Label:      strings.TrimSpace(label),
		LocalURLs:  server.ParseList(orDefault(os.Getenv("ALLOWED_CLUSTER_URLS"), server.InClusterURL)),
		LocalNames: names,
		LocalName:  server.FirstName(names, server.InClusterName),
		Values:     values,
	}

	q := metrics.WithLabels(tc, labels)
	s := &server.Server{
		Kube:          kc,
		Thanos:        q,
		Clusters:      clusters,
		Labels:        labels,
		GrafanaAlerts: grafanaAlerts,
		Panels:        panels,
		Snapshots:     &metrics.Snapshots{Q: q, ClusterLabel: clusters.Label, Labels: labels, GrafanaAlerts: grafanaAlerts, TTL: durationEnv("SNAPSHOT_TTL", 20*time.Second)},
		ThanosUIURL:   safeURL(os.Getenv("THANOS_UI_URL")),
		Log:           log,
	}
	ids := make([]string, len(panels))
	for i, p := range panels {
		ids[i] = p.ID
	}
	log.Info("config", "thanos", os.Getenv("THANOS_URL"), "clusterLabel", clusters.Label, "clusters", values, "panels", ids)

	addr := orDefault(os.Getenv("LISTEN_ADDR"), ":8080")
	srv := &http.Server{
		Addr:              addr,
		Handler:           logRequests(log, s.Handler()),
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      90 * time.Second, // rightsizing over 30 days can take a while
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	log.Info("listening", "addr", addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func logRequests(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		if r.URL.Path != "/healthz" {
			log.Info("request", "method", r.Method, "path", r.URL.Path, "query", r.URL.RawQuery,
				"app", r.Header.Get("Argocd-Application-Name"), "user", r.Header.Get("Argocd-Username"),
				"duration", time.Since(start).String())
		}
	})
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

func durationEnv(name string, def time.Duration) time.Duration {
	if d, err := time.ParseDuration(os.Getenv(name)); err == nil && d > 0 {
		return d
	}
	return def
}

func intEnv(name string, def int) int {
	if n, err := strconv.Atoi(os.Getenv(name)); err == nil && n > 0 {
		return n
	}
	return def
}

func safeURL(s string) string {
	if strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://") {
		return strings.TrimRight(s, "/")
	}
	return ""
}
