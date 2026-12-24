// Copyright 2026 Truvity B.V.. All rights reserved.
// SPDX-License-Identifier: MIT

package conformance_test

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"

	"github.com/truvity/cnpg/v2/pkg/drill"
)

// drillWithoutHistory proves what pkg/monthly relies on when it copies a
// backup whose timeline has no history file left: the real operator and plugin
// recover an archive on a later timeline that holds none. pgr, restored above
// and therefore on timeline 2, is given an archive of its own (restoreValues
// plus backup), takes a base backup, loses every *.history object, and is
// drilled.
func (s *suite) drillWithoutHistory(t *testing.T, restoreValues, endpoint string, sql func(cluster, query string) string) {
	t.Helper()

	s.mustIn(t, 5*time.Minute, "", "helm", "upgrade", "--install", "pgr", s.path("charts", "cnpg-cluster"), "--namespace", backupNS,
		"-f", restoreValues,
		"--set", "backup.enabled=true", "--set", "backup.bucketName="+bucket, "--set", "backup.s3Prefix=backup/pgr",
		"--set", "backup.endpoint="+endpoint, "--set", "backup.existingSecret=s3-credentials", "--set", "backup.retentionDays=7")

	// The instance restarts with the plugin; wait for a segment to arrive.
	eventually(t, 10*time.Minute, 5*time.Second, "pgr archives WAL", func() error {
		pod, err := s.primaryName(backupNS, "pgr")
		if err != nil {
			return err
		}

		out, err := s.run(context.Background(), "", "kubectl", "exec", "-n", backupNS, pod, "-c", "postgres", "--",
			"psql", "-X", "-A", "-t", "-U", "postgres", "-d", "app", "-c",
			"insert into points values (4) on conflict do nothing", "-c", "select pg_switch_wal()")
		if err != nil {
			return fmt.Errorf("%w: %s", err, out)
		}

		listing := s.kubectl(t, "exec", "-n", "object-store", "deployment/s3", "--", "awslocal", "s3", "ls", "--recursive", "s3://"+bucket+"/backup/pgr/")
		if !strings.Contains(listing, "/wals/00000002") {
			return fmt.Errorf("no segment of timeline 2 yet: %q", listing)
		}

		return nil
	})

	require.Equal(t, "2", sql("pgr", "select timeline_id from pg_control_checkpoint()"), "pgr is on a later timeline")

	_, err := s.apply(`apiVersion: postgresql.cnpg.io/v1
kind: Backup
metadata: {name: base-pgr, namespace: backup}
spec:
  method: plugin
  cluster: {name: pgr}
  pluginConfiguration: {name: barman-cloud.cloudnative-pg.io}
`)
	require.NoError(t, err)

	eventually(t, 10*time.Minute, 5*time.Second, "the base backup of pgr completes", func() error {
		phase := strings.TrimSpace(s.kubectl(t, "get", "backup", "base-pgr", "-n", backupNS, "-o", "jsonpath={.status.phase}"))
		if phase != "completed" {
			return fmt.Errorf("phase %q", phase)
		}

		return nil
	})

	s.kubectl(t, "exec", "-n", "object-store", "deployment/s3", "--", "awslocal", "s3", "rm", "--recursive",
		"--exclude", "*", "--include", "*.history*", "s3://"+bucket+"/backup/pgr/")

	listing := s.kubectl(t, "exec", "-n", "object-store", "deployment/s3", "--", "awslocal", "s3", "ls", "--recursive", "s3://"+bucket+"/backup/pgr/")
	require.NotContains(t, listing, ".history", "the archive holds no history file")

	k, err := drill.NewKubeClient(s.kubeconfig, "")
	require.NoError(t, err)

	port, stop := s.forward(t, "svc/pgr-restore-rw")

	var progress bytes.Buffer
	rep, err := drill.Run(context.Background(), drill.Deps{Kube: k, Out: &progress}, drill.Options{
		Namespace: backupNS, Cluster: "pgr",
		SidecarEnv: []corev1.EnvVar{
			{Name: "AWS_ACCESS_KEY_ID", Value: "test"},
			{Name: "AWS_SECRET_ACCESS_KEY", Value: "test"},
		},
		AllowStaticCredentials: true,
		MinRows:                map[string]int64{"app/public.points": 2},
		PGHost:                 "127.0.0.1",
		PGPort:                 port,
		Timeout:                15 * time.Minute,
		PollInterval:           5 * time.Second,
	})
	stop()
	t.Logf("cnpgctl drill progress:\n%s", progress.String())
	require.NoError(t, err)

	var text bytes.Buffer
	drill.WriteText(&text, rep)
	t.Logf("%s", text.String())
	assert.False(t, rep.Failed(), "the drill of an archive without history files failed: %s", rep.FirstFailure())
}
