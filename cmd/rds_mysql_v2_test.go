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
