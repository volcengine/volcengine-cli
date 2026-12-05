package cmd

import (
	"strings"
	"testing"
)

// Every RDS MySQL spelling without an explicit version calls rdsmysqlv2
// (API 2022-01-01); the retired 2018-01-01 service has no command of its own.
func TestRDSMySQLSpellingsCallCurrentVersion(t *testing.T) {
	for _, name := range []string{"rdsmysql", "rds_mysql", "rds_mysql_v2", "rdsmysqlv2"} {
		if got := cliServiceName(name); got != "rdsmysqlv2" {
			t.Errorf("cliServiceName(%q) = %q, want rdsmysqlv2", name, got)
		}
		got, _, err := rootCmd.Find([]string{name, "DescribeDBInstances"})
		if err != nil || got.Name() != "DescribeDBInstances" || got.Parent().Name() != name {
			t.Fatalf("%s DescribeDBInstances resolves to %v (err %v)", name, got.CommandPath(), err)
		}
		if strings.Contains(got.Parent().UsageTemplate(), "2018-01-01") {
			t.Errorf("%s help still carries the retirement notice", name)
		}
		if _, ok := publicActionParameterNames(name, "DescribeDBInstances")["PageSize"]; !ok {
			t.Errorf("%s DescribeDBInstances does not expose PageSize", name)
		}
	}
	for name, want := range map[string]string{"storage_ebs": "storageebs", "auto_scaling": "autoscaling", "ecs": "ecs"} {
		if got := cliServiceName(name); got != want {
			t.Errorf("cliServiceName(%q) = %q, want %q", name, got, want)
		}
	}
	// Default discovery shows only the current command.
	visible := strings.Join(rootSupport.GetVisibleSvcCompatible(), ",")
	if !strings.Contains(","+visible+",", ",rdsmysqlv2,") || strings.Contains(","+visible+",", ",rdsmysql,") || strings.Contains(","+visible+",", ",rds_mysql,") {
		t.Errorf("visible services = %s", visible)
	}
}

// Actions that exist only in the retired RDS MySQL 2018-01-01 keep the
// retirement and migration message instead of a generic unsupported action,
// with or without an explicit --version 2018-01-01. Nothing is sent.
func TestRDSMySQLRetiredOnlyActionsKeepMigrationMessage(t *testing.T) {
	reviewSafetyEnvironment(t)
	withIsolatedInvocationFlags(t)
	previousHook := executeInvocationHook
	calls := 0
	executeInvocationHook = func(_ *Context, _ invocationParams, _ func() (invocationInput, error)) error {
		calls++
		return nil
	}
	t.Cleanup(func() { executeInvocationHook = previousHook })
	for _, args := range [][]string{
		{"rdsmysql", "ListDBInstances"},
		{"rds_mysql", "ListDBInstanceIPLists", "--InstanceId", "x"},
		{"rdsmysqlv2", "ListDBInstances"},
		{"rdsmysql", "ListDBInstances", "--version", "2018-01-01"},
	} {
		err := reviewRunAPICommand(t, args...)
		if err == nil || !strings.Contains(err.Error(), "has been retired") || !strings.Contains(err.Error(), "rdsmysqlv2") {
			t.Errorf("%v: error = %v, want the retirement message", args, err)
		}
	}
	if err := reviewRunAPICommand(t, "rdsmysqlv2", "NoSuchAction"); err == nil || err.Error() != `"NoSuchAction" is not a supported action of "rdsmysqlv2"` {
		t.Errorf("unknown action error = %v", err)
	}
	if calls != 0 {
		t.Fatalf("execution calls = %d, want 0", calls)
	}
}
