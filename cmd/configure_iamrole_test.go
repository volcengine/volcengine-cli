package cmd

import (
	"regexp"
	"strings"
	"testing"
)

// iamRoleModeSpellings 是所有应当识别为 iamrole 模式的写法：对外声明的名称、
// 为兼容已有 profile 保留的旧名称，以及大小写、空白变体。
var iamRoleModeSpellings = []string{
	"iamrole", "IamRole", " IAMROLE ",
	"ramrolearn", "RamRoleArn",
}

// hiddenModeNamePattern 匹配不应对外展示的模式名称：旧名称 ramrolearn，以及从未发布的 iamroletrn。
var hiddenModeNamePattern = regexp.MustCompile(`(?i)ramrolearn|iamroletrn`)

func TestNormalizeProfileMode(t *testing.T) {
	for _, mode := range iamRoleModeSpellings {
		if got := normalizeProfileMode(mode); got != ModeIamRole {
			t.Errorf("normalizeProfileMode(%q) = %q, want %q", mode, got, ModeIamRole)
		}
	}
	for mode, want := range map[string]string{
		"":              "",
		"AK":            ModeAK,
		" SSO ":         ModeSSO,
		"console-login": ModeConsoleLogin,
		"OIDC":          ModeOIDC,
		"EcsRole":       ModeEcsRole,
		"iamroletrn":    "iamroletrn",
	} {
		if got := normalizeProfileMode(mode); got != want {
			t.Errorf("normalizeProfileMode(%q) = %q, want %q", mode, got, want)
		}
	}
}

func TestValidateProfileModeAcceptsIamRoleSpellings(t *testing.T) {
	var firstErr string
	for _, mode := range iamRoleModeSpellings {
		valid := &Profile{Name: "role", Mode: mode, AccessKey: "ak", SecretKey: "sk", RoleName: "role", AccountId: "2100000000"}
		if err := validateProfileMode(valid); err != nil {
			t.Fatalf("mode %q should be valid, got %v", mode, err)
		}

		missing := *valid
		missing.AccountId = ""
		err := validateProfileMode(&missing)
		if err == nil {
			t.Fatalf("mode %q should require --account-id", mode)
		}
		msg := err.Error()
		if !strings.Contains(msg, `"iamrole"`) || !strings.Contains(msg, "--account-id") {
			t.Fatalf("mode %q: error %q should name iamrole and --account-id", mode, msg)
		}
		if firstErr == "" {
			firstErr = msg
		} else if msg != firstErr {
			t.Fatalf("mode %q: error %q differs from %q", mode, msg, firstErr)
		}
	}
}

func TestValidateProfileModeUnsupportedListsOnlyIamRole(t *testing.T) {
	err := validateProfileMode(&Profile{Name: "bad", Mode: "bogus"})
	if err == nil {
		t.Fatal("expected unsupported mode error")
	}
	if !strings.Contains(err.Error(), "iamrole") || hiddenModeNamePattern.MatchString(err.Error()) {
		t.Fatalf("unsupported mode error should only list iamrole: %v", err)
	}
}

// iamroletrn 从未发布过，不能被当作 iamrole 接受。
func TestValidateProfileModeRejectsIamRoleTrn(t *testing.T) {
	err := validateProfileMode(&Profile{Name: "role", Mode: "iamroletrn", AccessKey: "ak", SecretKey: "sk", RoleName: "role", AccountId: "2100000000"})
	if err == nil || !strings.Contains(err.Error(), "unsupported mode") {
		t.Fatalf("expected iamroletrn to be unsupported, got %v", err)
	}
}

// configure set 按传入的原值保存 mode，避免新版 CLI 把已有 profile 改写成
// 旧版 SDK、Terraform 等还不认识的 iamrole。
func TestConfigureSetStoresIamRoleModeAsGiven(t *testing.T) {
	for _, mode := range []string{"ramrolearn", "RamRoleArn", "iamrole"} {
		t.Run(mode, func(t *testing.T) {
			_, cleanupConfigDir := withTestConfigDir(t)
			defer cleanupConfigDir()
			defer resetProfileFlagsForTest(t)()
			defer withTestCtxConfig(t, &Configure{Profiles: map[string]*Profile{}})()

			setCmd := newConfigureSetCmd()
			setCmd.SetArgs([]string{
				"--profile", "role",
				"--mode", mode,
				"--region", "cn-beijing",
				"--access-key", "ak",
				"--secret-key", "sk",
				"--role-name", "role",
				"--account-id", "2100000000",
			})
			if err := setCmd.Execute(); err != nil {
				t.Fatalf("configure set --mode %s: %v", mode, err)
			}
			p := LoadConfig().Profiles["role"]
			if p == nil || p.Mode != mode {
				t.Fatalf("stored profile = %+v, want mode %q", p, mode)
			}
		})
	}
}

func TestConfigureSetHelpDeclaresOnlyIamRole(t *testing.T) {
	for _, language := range []Language{LanguageEnglish, LanguageSimplifiedChinese} {
		t.Run(string(language), func(t *testing.T) {
			defer setLanguageForTest(language)()
			defer resetProfileFlagsForTest(t)()

			cmd := newConfigureSetCmd()
			var b strings.Builder
			cmd.SetOut(&b)
			cmd.SetErr(&b)
			cmd.SetArgs([]string{"--help"})
			if err := cmd.Execute(); err != nil {
				t.Fatalf("help execute: %v", err)
			}
			out := b.String()
			if !strings.Contains(out, "--mode iamrole ") {
				t.Fatalf("help output should show an iamrole example:\n%s", out)
			}
			if loc := hiddenModeNamePattern.FindString(out); loc != "" {
				t.Fatalf("help output should not mention mode %q:\n%s", loc, out)
			}
		})
	}
}

func TestIamRoleSpellingsShareCredentialIdentityAndDebugMode(t *testing.T) {
	base := Profile{Name: "role", AccessKey: "ak", RoleName: "role", AccountId: "2100000000"}
	var identity string
	for _, mode := range iamRoleModeSpellings {
		p := base
		p.Mode = mode
		if got := debugCredentialMode(&p); got != ModeIamRole {
			t.Errorf("debugCredentialMode(%q) = %q, want %q", mode, got, ModeIamRole)
		}
		got := profileCredentialIdentity(&p)
		if identity == "" {
			identity = got
		} else if got != identity {
			t.Errorf("mode %q produced a different credential identity", mode)
		}
	}
	oidc := base
	oidc.Mode = ModeOIDC
	if profileCredentialIdentity(&oidc) == identity {
		t.Error("oidc profile should not share the iamrole credential identity")
	}
}
