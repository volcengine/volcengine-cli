package cmd

import (
	"encoding/json"
	"io/ioutil"
	"os"
	"path/filepath"
	"testing"
)

func TestMain(m *testing.M) {
	setCurrentLanguage(LanguageEnglish)
	// SDK requests now persist a client ID. Keep the default configuration
	// directory inside the test suite's temporary workspace.
	directory, err := ioutil.TempDir("", "volcengine-cli-suite-*")
	if err != nil {
		panic(err)
	}
	restore := withConfigDirForTest(directory)
	code := m.Run()
	restore()
	_ = os.RemoveAll(directory)
	os.Exit(code)
}

func tempDirForTest(t *testing.T) string {
	t.Helper()
	dir, err := ioutil.TempDir("", "volcengine-cli-test-*")
	if err != nil {
		t.Fatalf("create temp dir: %v", err)
	}
	return dir
}

func setenvForTest(t *testing.T, key, value string) func() {
	t.Helper()
	oldValue, existed := os.LookupEnv(key)
	if err := os.Setenv(key, value); err != nil {
		t.Fatalf("set env %s: %v", key, err)
	}
	return func() {
		if existed {
			_ = os.Setenv(key, oldValue)
		} else {
			_ = os.Unsetenv(key)
		}
	}
}

func unsetenvForTest(t *testing.T, key string) func() {
	t.Helper()
	oldValue, existed := os.LookupEnv(key)
	if err := os.Unsetenv(key); err != nil {
		t.Fatalf("unset env %s: %v", key, err)
	}
	return func() {
		if existed {
			_ = os.Setenv(key, oldValue)
		} else {
			_ = os.Unsetenv(key)
		}
	}
}

func cleanupDirForTest(dir string) func() {
	return func() {
		if dir != "" {
			_ = os.RemoveAll(filepath.Clean(dir))
		}
	}
}

func withConfigDirForTest(dir string) func() {
	oldFunc := configFileDirFunc
	configFileDirFunc = func() (string, error) {
		return dir, nil
	}
	return func() {
		configFileDirFunc = oldFunc
	}
}

// useConfigOnDiskForTest 把内存中的配置写入独立的临时配置目录。凭证与 profile 选择由
// SDK（defaults.SelectCliProfile / NewCliOrDefaultCredentials）从 config.json 读取，
// 因此依赖 profile 选择的测试需要让磁盘上的配置与 ctx.config 一致。
func useConfigOnDiskForTest(t *testing.T, cfg *Configure) {
	t.Helper()
	dir := tempDirForTest(t)
	restore := withConfigDirForTest(dir)
	t.Cleanup(func() {
		restore()
		_ = os.RemoveAll(dir)
	})
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("marshal config: %v", err)
	}
	if err := ioutil.WriteFile(filepath.Join(dir, ConfigFile), data, 0600); err != nil {
		t.Fatalf("write config: %v", err)
	}
}
