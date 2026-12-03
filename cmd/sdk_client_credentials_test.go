package cmd

import (
	"encoding/json"
	"io/ioutil"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/volcengine/volcengine-go-sdk/volcengine/credentials"
)

// 凭证选择由 SDK defaults.NewCliOrDefaultCredentials 完成；以下用例在 ve 侧验证接入后的行为。

func credentialTestConfig(current string) *Configure {
	return &Configure{
		Current: current,
		Profiles: map[string]*Profile{
			"cur": {Name: "cur", Mode: ModeAK, AccessKey: "AK_CUR", SecretKey: "SK_CUR", Region: "cn-beijing"},
			"env": {Name: "env", Mode: ModeAK, AccessKey: "AK_ENV", SecretKey: "SK_ENV", Region: "cn-shanghai"},
		},
	}
}

func isolateCredentialEnvForTest(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"VOLCENGINE_PROFILE", "VOLCSTACK_PROFILE", "VOLCENGINE_DISABLE_DEFAULT_CREDENTIALS",
		"VOLCENGINE_ACCESS_KEY", "VOLCENGINE_SECRET_KEY", "VOLCENGINE_SESSION_TOKEN",
		"VOLCSTACK_ACCESS_KEY", "VOLCSTACK_SECRET_KEY", "VOLCSTACK_ACCESS_KEY_ID", "VOLCSTACK_SECRET_ACCESS_KEY",
		"VOLCENGINE_REGION", "VOLCENGINE_CLI_CONFIG_FILE",
	} {
		t.Cleanup(unsetenvForTest(t, key))
	}
}

func newCredentialTestContext(t *testing.T, cfg *Configure, args ...string) *Context {
	t.Helper()
	c := NewContext()
	c.config = cfg
	if cfg != nil {
		useConfigOnDiskForTest(t, cfg)
		// CliProvider 与 HEAD 一致按 SDK 默认规则解析配置路径；测试中指向同一临时文件，
		// 避免读取真实的 ~/.volcengine/config.json（调用方已设置时保留）。
		if os.Getenv("VOLCENGINE_CLI_CONFIG_FILE") == "" {
			dir, err := configFileDirFunc()
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv("VOLCENGINE_CLI_CONFIG_FILE", filepath.Join(dir, ConfigFile))
		}
	}
	if len(args) > 0 {
		if _, err := NewParser(args).ReadArgs(c); err != nil {
			t.Fatalf("ReadArgs: %v", err)
		}
	}
	return c
}

func clientAccessKey(t *testing.T, sdk *SdkClient) string {
	t.Helper()
	v, err := sdk.Config.Credentials.Get()
	if err != nil {
		t.Fatalf("Credentials.Get: %v", err)
	}
	return v.AccessKeyID
}

func TestNewSimpleClientSelectedProfileWinsOverEnvCredentials(t *testing.T) {
	isolateCredentialEnvForTest(t)
	t.Setenv("VOLCENGINE_ACCESS_KEY", "AK_FROM_ENV")
	t.Setenv("VOLCENGINE_SECRET_KEY", "SK_FROM_ENV")
	// VOLCENGINE_PROFILE 指向另一个存在的 profile：current 优先，provider 不会再按 env 重新解析。
	t.Setenv("VOLCENGINE_PROFILE", "env")

	sdk, err := NewSimpleClient(newCredentialTestContext(t, credentialTestConfig("cur")))
	if err != nil {
		t.Fatalf("NewSimpleClient: %v", err)
	}
	if ak := clientAccessKey(t, sdk); ak != "AK_CUR" {
		t.Fatalf("AK = %q, want AK_CUR", ak)
	}
	if *sdk.Config.Region != "cn-beijing" {
		t.Fatalf("region = %q, want profile region", *sdk.Config.Region)
	}
}

func TestNewSimpleClientExplicitProfileCredentials(t *testing.T) {
	isolateCredentialEnvForTest(t)
	sdk, err := NewSimpleClient(newCredentialTestContext(t, credentialTestConfig("cur"), "---profile", " env "))
	if err != nil {
		t.Fatalf("NewSimpleClient: %v", err)
	}
	if ak := clientAccessKey(t, sdk); ak != "AK_ENV" || *sdk.Config.Region != "cn-shanghai" {
		t.Fatalf("AK=%q region=%q, want explicit profile", ak, *sdk.Config.Region)
	}
}

func TestNewSimpleClientMissingCurrentProfileUsesDefaultChain(t *testing.T) {
	isolateCredentialEnvForTest(t)
	t.Setenv("VOLCENGINE_ACCESS_KEY", "AK_FROM_ENV")
	t.Setenv("VOLCENGINE_SECRET_KEY", "SK_FROM_ENV")
	t.Setenv("VOLCENGINE_REGION", "cn-guangzhou")
	t.Setenv("VOLCENGINE_PROFILE", "env") // current 非空时不看 env profile

	sdk, err := NewSimpleClient(newCredentialTestContext(t, credentialTestConfig("gone")))
	if err != nil {
		t.Fatalf("NewSimpleClient: %v", err)
	}
	if ak := clientAccessKey(t, sdk); ak != "AK_FROM_ENV" || *sdk.Config.Region != "cn-guangzhou" {
		t.Fatalf("AK=%q region=%q, want default chain", ak, *sdk.Config.Region)
	}
}

func TestNewSimpleClientDisableDefaultCredentials(t *testing.T) {
	isolateCredentialEnvForTest(t)
	t.Setenv("VOLCENGINE_DISABLE_DEFAULT_CREDENTIALS", "true")
	t.Setenv("VOLCENGINE_REGION", "cn-beijing")

	_, err := NewSimpleClient(newCredentialTestContext(t, credentialTestConfig("")))
	if err == nil || !strings.Contains(err.Error(), "VOLCENGINE_DISABLE_DEFAULT_CREDENTIALS=true") {
		t.Fatalf("err = %v, want disabled default chain error", err)
	}

	// 未选中 profile 时，调用方提供的凭证优先于（被禁用的）默认凭证链。
	override := credentials.NewStaticCredentials("AK_OVERRIDE", "SK_OVERRIDE", "")
	sdk, err := newSimpleClient(newCredentialTestContext(t, credentialTestConfig("")), override)
	if err != nil {
		t.Fatalf("newSimpleClient with override: %v", err)
	}
	if ak := clientAccessKey(t, sdk); ak != "AK_OVERRIDE" {
		t.Fatalf("AK = %q, want AK_OVERRIDE", ak)
	}
}

func TestNewSimpleClientSelectedProfileWinsOverCredentialOverride(t *testing.T) {
	isolateCredentialEnvForTest(t)
	override := credentials.NewStaticCredentials("AK_OVERRIDE", "SK_OVERRIDE", "")
	sdk, err := newSimpleClient(newCredentialTestContext(t, credentialTestConfig("cur")), override)
	if err != nil {
		t.Fatalf("newSimpleClient: %v", err)
	}
	if ak := clientAccessKey(t, sdk); ak != "AK_CUR" {
		t.Fatalf("AK = %q, want AK_CUR", ak)
	}
}

func TestNewSimpleClientNilConfigIgnoresProfileFlag(t *testing.T) {
	isolateCredentialEnvForTest(t)
	t.Setenv("VOLCENGINE_ACCESS_KEY", "AK_FROM_ENV")
	t.Setenv("VOLCENGINE_SECRET_KEY", "SK_FROM_ENV")
	t.Setenv("VOLCENGINE_REGION", "cn-beijing")
	// ve 未能加载配置（ctx.config 为 nil）时即使磁盘上有可用配置也不选择 profile，与 HEAD 一致。
	useConfigOnDiskForTest(t, credentialTestConfig("cur"))

	sdk, err := NewSimpleClient(newCredentialTestContext(t, nil, "---profile", "cur"))
	if err != nil {
		t.Fatalf("NewSimpleClient: %v", err)
	}
	if ak := clientAccessKey(t, sdk); ak != "AK_FROM_ENV" {
		t.Fatalf("AK = %q, want AK_FROM_ENV", ak)
	}
}

// VOLCENGINE_CLI_CONFIG_FILE 指向另一个文件时：profile 仍从 ve 的 config.json 选择，
// CliProvider 按 SDK 默认规则读取 VOLCENGINE_CLI_CONFIG_FILE（与 HEAD 一致）。
func TestNewSimpleClientCliConfigFileEnvParity(t *testing.T) {
	isolateCredentialEnvForTest(t)
	other := map[string]interface{}{
		"current": "env",
		"profiles": map[string]interface{}{
			"cur": map[string]interface{}{"mode": "ak", "access-key": "AK_OTHER_FILE", "secret-key": "SK", "region": "ap-southeast-1"},
		},
	}
	data, err := json.Marshal(other)
	if err != nil {
		t.Fatal(err)
	}
	otherPath := filepath.Join(tempDirForTest(t), "other.json")
	t.Cleanup(cleanupDirForTest(filepath.Dir(otherPath)))
	if err := ioutil.WriteFile(otherPath, data, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VOLCENGINE_CLI_CONFIG_FILE", otherPath)

	sdk, err := NewSimpleClient(newCredentialTestContext(t, credentialTestConfig("cur")))
	if err != nil {
		t.Fatalf("NewSimpleClient: %v", err)
	}
	if ak := clientAccessKey(t, sdk); ak != "AK_OTHER_FILE" || *sdk.Config.Region != "cn-beijing" {
		t.Fatalf("AK=%q region=%q, want AK_OTHER_FILE with region from ve's profile", ak, *sdk.Config.Region)
	}
}
